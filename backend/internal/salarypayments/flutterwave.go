package salarypayments

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
)

type FlutterwaveFlow struct {
	Pool             *pgxpool.Pool
	Client           *flutterwavesandbox.Client
	Enc              *security.Encryptor
	Secret           string
	AllowIncoming    bool
	PayoutEnc        *security.Encryptor
	PayoutCap        int64
	hostedAssessment bool
	HostedManual     bool
}

func NewFlutterwaveFlow(pool *pgxpool.Pool, c *flutterwavesandbox.Client, enc *security.Encryptor, secret, env string) (*FlutterwaveFlow, error) {
	if pool == nil || c == nil || enc == nil || len(secret) < 32 || !AllowedEnvironment(env) {
		return nil, ErrUnsafeEnvironment
	}
	cfg := pool.Config().ConnConfig
	if !AllowedDatabase(cfg.Host, cfg.Database) {
		return nil, ErrUnsafeEnvironment
	}
	for _, f := range cfg.Fallbacks {
		if !AllowedDatabase(f.Host, cfg.Database) {
			return nil, ErrUnsafeEnvironment
		}
	}
	return &FlutterwaveFlow{Pool: pool, Client: c, Enc: enc, Secret: secret}, nil
}

type FlutterwaveAccount struct {
	ID         uuid.UUID `json:"id"`
	Last4      string    `json:"last4"`
	Reference  string    `json:"-"`
	OrderRef   string    `json:"-"`
	RequestRef string    `json:"-"`
	Cipher     []byte    `json:"-"`
}

func flutterwaveAccount(ctx context.Context, tx pgx.Tx, user uuid.UUID) (FlutterwaveAccount, error) {
	var a FlutterwaveAccount
	if e := kyc.RequireSandboxFinancialEligibility(ctx, tx, user, "test"); e != nil {
		return a, e
	}
	e := tx.QueryRow(ctx, `SELECT s.id,s.account_number_last4::text,b.provider_flw_ref,b.provider_order_ref,b.request_reference,s.account_number_ciphertext FROM salary_accounts s JOIN flutterwave_account_bindings b ON b.salary_account_id=s.id WHERE s.user_id=$1 AND s.provider='flutterwave' AND s.environment='test' AND s.status='provisioned' AND s.currency_code='NGN' AND s.provider_account_id=b.provider_order_ref AND b.state='active' FOR UPDATE OF s,b`, user).Scan(&a.ID, &a.Last4, &a.Reference, &a.OrderRef, &a.RequestRef, &a.Cipher)
	return a, e
}

// Same rule planner; preview gross only, actual available amount is verified net.
func (f *FlutterwaveFlow) FlutterwavePreview(ctx context.Context, tx pgx.Tx, user uuid.UUID, amount int64) (AdminPayinPreview, FlutterwaveAccount, error) {
	var p AdminPayinPreview
	if amount <= 0 || amount > MaxPayinKobo {
		return p, FlutterwaveAccount{}, ErrInvalid
	}
	a, e := flutterwaveAccount(ctx, tx, user)
	if e != nil {
		return p, a, e
	}
	rules, e := loadSplitRules(ctx, tx, user)
	if e != nil {
		return p, a, e
	}
	if e = f.preparePayoutRules(ctx, tx, user, rules); e != nil {
		return p, a, e
	}
	s, e := planSplit(amount, rules)
	p = AdminPayinPreview{a.ID.String(), "******" + a.Last4, s}
	return p, a, e
}

// The only webhook fields persisted are provider ID and event type. No raw PII.
func (f *FlutterwaveFlow) Webhook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	h := r.Header.Values("verif-hash")
	if len(h) != 1 || subtle.ConstantTimeCompare([]byte(h[0]), []byte(f.Secret)) != 1 {
		log.Printf("Flutterwave webhook rejected: authentication header_count=%d", len(h))
		w.WriteHeader(401)
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if e != nil {
		log.Print("Flutterwave webhook rejected: unreadable body")
		w.WriteHeader(400)
		return
	}
	var v struct {
		Event string `json:"event"`
		Data  struct {
			ID json.Number `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &v) != nil {
		log.Print("Flutterwave webhook rejected: invalid event payload")
		w.WriteHeader(400)
		return
	}
	chargeID, parseErr := strconv.ParseInt(string(v.Data.ID), 10, 64)
	if parseErr != nil || chargeID <= 0 {
		log.Print("Flutterwave webhook rejected: invalid numeric event ID")
		w.WriteHeader(400)
		return
	}
	if v.Event != "charge.completed" && v.Event != "transfer.completed" {
		w.WriteHeader(200)
		return
	}
	digest := sha256.Sum256(b)
	key := fmt.Sprintf("%s:%d", v.Event, chargeID)
	_, e = f.Pool.Exec(r.Context(), `INSERT INTO provider_events(provider,environment,external_event_id,event_type,provider_reference,payload_hash,sanitized_payload,signature_verified) VALUES('flutterwave','sandbox',$1,$2,$3,$4,jsonb_build_object('id',$3::text),true) ON CONFLICT(provider,environment,external_event_id) DO NOTHING`, key, v.Event, fmt.Sprint(chargeID), hex.EncodeToString(digest[:]))
	if e != nil {
		log.Printf("Flutterwave webhook persistence failed: error_type=%T sqlstate=%s", e, flutterwaveSQLState(e))
		w.WriteHeader(503)
		return
	}
	log.Printf("Flutterwave webhook accepted: charge_or_transfer_id=%d", chargeID)
	w.WriteHeader(200)
}

// Worker claims a short retry lease before performing provider I/O. A lease
// expires on crash; receipt and event finalization still happen atomically.
func (f *FlutterwaveFlow) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f.processBatch(ctx)
			f.processPayouts(ctx)
			f.reconcileRecordedBatch(ctx)
		}
	}
}
func (f *FlutterwaveFlow) processBatch(ctx context.Context) {
	for i := 0; i < 10; i++ {
		var event uuid.UUID
		var chargeID int64
		var runID string
		// A charge may arrive before the admin HTTP request persists its provider ID.
		// The owner-locked incoming path checks open runs again before any credit.
		e := f.Pool.QueryRow(ctx, `WITH candidate AS (
   SELECT p.id FROM provider_events p
   WHERE p.provider='flutterwave' AND p.environment='sandbox' AND p.event_type='charge.completed'
    AND p.signature_verified AND p.processing_status='received'
    AND p.provider_reference ~ '^[1-9][0-9]{0,17}$'
    AND p.external_event_id='charge.completed:'||p.provider_reference
    AND (p.flutterwave_retry_at IS NULL OR p.flutterwave_retry_at<=NOW())
    AND ($1::boolean OR EXISTS(SELECT 1 FROM flutterwave_payin_runs r WHERE r.charge_id::text=p.provider_reference AND r.state='awaiting_event'))
   ORDER BY p.flutterwave_retry_at NULLS FIRST,p.received_at,p.id LIMIT 1 FOR UPDATE SKIP LOCKED
  ) UPDATE provider_events p SET flutterwave_retry_at=NOW()+interval '2 minutes'
    FROM candidate c WHERE p.id=c.id RETURNING p.id,p.provider_reference::bigint`, f.AllowIncoming).Scan(&event, &chargeID)
		if errors.Is(e, pgx.ErrNoRows) {
			return
		}
		if e != nil {
			log.Print("Flutterwave event query unavailable")
			return
		}
		e = f.Pool.QueryRow(ctx, `SELECT id::text FROM flutterwave_payin_runs WHERE charge_id=$1`, chargeID).Scan(&runID)
		if errors.Is(e, pgx.ErrNoRows) {
			if f.AllowIncoming {
				e = f.processIncoming(ctx, event, chargeID)
			} else {
				continue
			}
		} else if e == nil {
			var run uuid.UUID
			run, e = uuid.Parse(runID)
			if e == nil {
				e = f.process(ctx, run, chargeID)
			}
		}
		if e != nil {
			log.Printf("Flutterwave event deferred: event=%s error_type=%T", event, e)
		}
	}
}
func (f *FlutterwaveFlow) process(ctx context.Context, run uuid.UUID, chargeID int64) error {
	return f.processVerifiedRun(ctx, run, chargeID, uuid.Nil, false)
}

// ReconcileHostedRun accepts only an existing hosted sandbox intent. The caller
// must authenticate and authorize the administrator before invoking this method.
// No new charge is created, and the provider response is independently matched.
func (f *FlutterwaveFlow) ReconcileHostedRun(ctx context.Context, run, admin uuid.UUID) error {
	if !f.hostedAssessment || !f.AllowIncoming || admin == uuid.Nil || run == uuid.Nil {
		return ErrUnsafeEnvironment
	}
	var chargeID int64
	var state string
	if err := f.Pool.QueryRow(ctx, `SELECT state,COALESCE(charge_id,0) FROM flutterwave_payin_runs WHERE id=$1 AND admin_id=$2`, run, admin).Scan(&state, &chargeID); err != nil {
		return err
	}
	if state == "processed" {
		return nil
	}
	if state != "awaiting_event" || chargeID <= 0 {
		return ErrConflict
	}
	return f.processVerifiedRun(ctx, run, chargeID, admin, true)
}

func (f *FlutterwaveFlow) processVerifiedRun(ctx context.Context, run uuid.UUID, chargeID int64, admin uuid.UUID, apiReconcile bool) (retErr error) {
	stage := "provider_api"
	if apiReconcile && (!f.hostedAssessment || !f.AllowIncoming) {
		return ErrUnsafeEnvironment
	}
	defer func() {
		if retErr != nil {
			log.Printf("Flutterwave run blocked: run=%s charge=%d stage=%s error_type=%T sqlstate=%s", run, chargeID, stage, retErr, flutterwaveSQLState(retErr))
			retErr = &FlutterwaveRunError{Stage: stage, Err: retErr}
		} else {
			log.Printf("Flutterwave run completed: run=%s charge=%d", run, chargeID)
		}
	}()
	c, e := f.Client.Charge(ctx, chargeID)
	if e != nil {
		log.Printf("Flutterwave run verification unavailable: run=%s", run)
		return e
	}
	stage = "provider_evidence"
	log.Printf("Flutterwave verified fields: charge=%d receiving_account_present=%t receiving_account_last4_available=%t", chargeID, c.Meta.Account != "", len(c.Meta.Account) == 10)
	// Full evidence is validated after the recorded run and account are locked.
	// A missing optional receiving-account field needs independent account lookup.
	var ev flutterwavesandbox.Evidence
	stage = "begin_transaction"
	tx, e := f.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	var user, salary uuid.UUID
	var amount int64
	var state string
	var storedCharge int64
	// Find owner first, then lock user/KYC/account before locking run, matching admin lock order.
	stage = "run_owner"
	e = tx.QueryRow(ctx, `SELECT user_id FROM flutterwave_payin_runs WHERE id=$1`, run).Scan(&user)
	if e != nil {
		return e
	}
	stage = "customer_eligibility_and_account"
	a, e := flutterwaveAccount(ctx, tx, user)
	if e != nil {
		return e
	}
	stage = "run_binding"
	e = tx.QueryRow(ctx, `SELECT salary_account_id,amount_kobo,state,charge_id FROM flutterwave_payin_runs WHERE id=$1 AND user_id=$2 FOR UPDATE`, run, user).Scan(&salary, &amount, &state, &storedCharge)
	if e != nil {
		return e
	}
	if state == "processed" {
		// A genuine late webhook after API reconciliation is acknowledged but
		// never posts another receipt. The original event remains unchanged.
		stage = "ignore_late_webhook"
		if _, e = tx.Exec(ctx, `UPDATE provider_events SET processing_status='ignored',failure_reason='receipt_already_processed',processed_at=NOW() WHERE provider='flutterwave' AND environment='sandbox' AND external_event_id=$1 AND signature_verified AND processing_status='received'`, fmt.Sprintf("charge.completed:%d", chargeID)); e != nil {
			return e
		}
		return tx.Commit(ctx)
	}
	if state != "awaiting_event" || salary != a.ID || storedCharge != chargeID {
		return ErrConflict
	}
	stage = "account_decryption"
	plain, e := f.Enc.Decrypt(a.Cipher, []byte("paysplit:salary-account:v1:"+user.String()+":"+a.ID.String()))
	if e != nil {
		return e
	}
	stage = "provider_account_reference_amount_match"
	if c.Meta.Account == "" && f.hostedAssessment && strings.HasPrefix(a.Reference, "MockFLWRef-") {
		// The recorded provider charge ID, immutable unique reference, exact
		// amount and independently retrieved original virtual account must agree.
		// Never infer ownership from the sender, last four digits or admin input.
		stage = "provider_virtual_account_lookup"
		verified, err := f.Client.GetTestAccount(ctx, a.OrderRef)
		if err != nil {
			return err
		}
		stage = "provider_account_reference_amount_match"
		ev, e = c.MatchRecordedAccount(a.RequestRef, string(plain), a.OrderRef, a.Reference, amount, verified)
	} else {
		ev, e = c.Match(a.RequestRef, string(plain), amount)
	}
	if e != nil {
		return e
	}
	if ev.SettledKobo == nil || ev.AmountKobo > MaxPayinKobo {
		return ErrInvalid
	}
	stage = "provider_event_record"
	var event uuid.UUID
	source := "flutterwave_verified_webhook"
	if admin != uuid.Nil {
		// Bind reconciliation to the original administrator and existing run.
		var owner uuid.UUID
		if e = tx.QueryRow(ctx, `SELECT admin_id FROM flutterwave_payin_runs WHERE id=$1`, run).Scan(&owner); e != nil {
			return e
		}
		if owner != admin || !f.hostedAssessment {
			return ErrUnsafeEnvironment
		}
	}
	e = tx.QueryRow(ctx, `SELECT id FROM provider_events WHERE provider='flutterwave' AND environment='sandbox' AND external_event_id=$1 AND signature_verified AND processing_status='received' FOR UPDATE`, fmt.Sprintf("charge.completed:%d", chargeID)).Scan(&event)
	if errors.Is(e, pgx.ErrNoRows) && apiReconcile {
		// Evidence obtained by authenticated provider API, NOT a webhook.
		// Store separate event type/key; never claim a verified signature.
		source = "flutterwave_verified_api_reconciliation"
		proof, err := json.Marshal(map[string]any{"chargeId": chargeID, "runId": run.String(), "grossKobo": ev.AmountKobo, "feeKobo": ev.FeeKobo + ev.MerchantFeeKobo, "settledKobo": *ev.SettledKobo, "currency": "NGN", "source": "provider_api"})
		if err != nil {
			return err
		}
		digest := sha256.Sum256(proof)
		e = tx.QueryRow(ctx, `INSERT INTO provider_events(provider,environment,external_event_id,event_type,provider_reference,payload_hash,sanitized_payload,signature_verified) VALUES('flutterwave','sandbox',$1,'charge.api_reconciled',$2,$3,$4::jsonb,false) RETURNING id`, fmt.Sprintf("charge.api_reconciled:%d", chargeID), fmt.Sprint(chargeID), hex.EncodeToString(digest[:]), string(proof)).Scan(&event)
	}
	if e != nil {
		return e
	}
	// This flow refuses any prior simulator activity on the same customer, to avoid mixing funds.
	stage = "mixed_history_check"
	var mixed bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM transactions WHERE user_id=$1 AND (provider IS DISTINCT FROM 'flutterwave' OR provider_environment IS DISTINCT FROM 'sandbox' OR status IN ('pending','processing','requires_reconciliation')))`, user).Scan(&mixed)
	if e != nil {
		return e
	}
	if mixed {
		return errors.New("mixed provider history requires review")
	}
	stage = "load_active_rules"
	rules, e := loadSplitRules(ctx, tx, user)
	if e != nil {
		return e
	}
	stage = "sandbox_payout_policy"
	if f.hostedAssessment {
		if amount > hostedReceiptMaxKobo {
			return ErrInvalid
		}
		// The existing planner records disabled beneficiary payouts as failed
		// without debiting funds; a confirmed salary must still be credited.
	}
	stage = "prepare_rules"
	if e = f.preparePayoutRules(ctx, tx, user, rules); e != nil {
		return e
	}
	stage = "plan_split"
	plan, e := planSplitAvailable(amount, *ev.SettledKobo, rules)
	if e != nil {
		return e
	}
	stage = "post_receipt_and_ledger"
	payment, balance, e := postFlutterwaveReceipt(ctx, tx, user, salary, event, ev)
	if e != nil {
		return e
	}
	stage = "post_split_or_manual_availability"
	var execution any
	if f.hostedAssessment && f.HostedManual && len(rules) == 0 {
		if e = markManualAvailable(ctx, tx, user, payment); e != nil {
			return e
		}
	} else {
		result, err := persistSplitProvider(ctx, tx, user, payment, balance, amount, *ev.SettledKobo, rules, plan, "automatic", source, "", "flutterwave")
		if err != nil {
			return err
		}
		execution = result.ID
	}
	stage = "finalize_provider_event"
	_, e = tx.Exec(ctx, `UPDATE provider_events SET processing_status='processed',processed_at=NOW() WHERE id=$1`, event)
	if e != nil {
		return e
	}
	stage = "finalize_run"
	_, e = tx.Exec(ctx, `UPDATE flutterwave_payin_runs SET state='processed',salary_payment_id=$2,split_execution_id=$3::text::uuid WHERE id=$1`, run, payment, execution)
	if e != nil {
		return e
	}
	stage = "audit_reconciliation"
	if admin != uuid.Nil {
		if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id,metadata) VALUES('admin',$1,'flutterwave_payin_reconciled','flutterwave_payin_run',$2,jsonb_build_object('source',$3::text,'chargeId',$4::bigint,'salaryPaymentId',$5::uuid::text))`, admin, run, source, chargeID, payment); e != nil {
			return e
		}
	}
	if apiReconcile && admin == uuid.Nil {
		if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','flutterwave_payin_reconciled','flutterwave_payin_run',$1,jsonb_build_object('source',$2::text,'chargeId',$3::bigint,'salaryPaymentId',$4::uuid::text))`, run, source, chargeID, payment); e != nil {
			return e
		}
	}
	stage = "commit"
	return tx.Commit(ctx)
}
func postFlutterwaveReceipt(ctx context.Context, tx pgx.Tx, user, salary, event uuid.UUID, ev flutterwavesandbox.Evidence) (uuid.UUID, uuid.UUID, error) {
	return postFlutterwaveReceiptOrigin(ctx, tx, user, salary, event, ev, false)
}
func postFlutterwaveReceiptOrigin(ctx context.Context, tx pgx.Tx, user, salary, event uuid.UUID, ev flutterwavesandbox.Evidence, incoming bool) (uuid.UUID, uuid.UUID, error) {
	origin, kind := "admin_sandbox", "admin_test_payin"
	if incoming {
		origin, kind = "provider", "salary_credit"
	}

	var p, b, c, t, j uuid.UUID
	zero := uuid.Nil
	if !ev.ExpectedMatched || ev.Environment != "test" || ev.Status != "successful" || ev.Currency != "NGN" || ev.ID <= 0 || ev.SettledKobo == nil || ev.AmountKobo <= 0 || ev.AmountKobo > MaxPayinKobo || *ev.SettledKobo <= 0 || *ev.SettledKobo > ev.AmountKobo || ev.FeeKobo < 0 || ev.MerchantFeeKobo < 0 || ev.AmountKobo-*ev.SettledKobo != ev.FeeKobo+ev.MerchantFeeKobo {
		return zero, zero, ErrInvalid
	}
	net := *ev.SettledKobo
	fee := ev.AmountKobo - net
	ref := fmt.Sprintf("flw-charge-%d", ev.ID)
	if _, e := tx.Exec(ctx, `INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,provider,provider_environment,currency_code) VALUES('provider_cash:flutterwave:sandbox:NGN','Flutterwave sandbox net settlement','provider_cash','asset','debit','flutterwave','sandbox','NGN') ON CONFLICT(provider,provider_environment,currency_code) WHERE account_role='provider_cash' DO NOTHING`); e != nil {
		return zero, zero, e
	}
	if _, e := tx.Exec(ctx, `INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,user_id,salary_account_id,currency_code) VALUES('salary_balance:'||$2::uuid::text,'Flutterwave sandbox salary balance','salary_balance','liability','credit',$1,$2,'NGN') ON CONFLICT(salary_account_id) WHERE account_role='salary_balance' DO NOTHING`, user, salary); e != nil {
		return zero, zero, e
	}
	if e := tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE account_role='provider_cash' AND provider='flutterwave' AND provider_environment='sandbox' AND currency_code='NGN' AND account_type='asset' AND normal_side='debit' AND status='active' FOR UPDATE`).Scan(&c); e != nil {
		return zero, zero, e
	}
	if e := tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE salary_account_id=$1 AND user_id=$2 AND account_role='salary_balance' AND account_type='liability' AND normal_side='credit' AND currency_code='NGN' AND status='active' FOR UPDATE`, salary, user).Scan(&b); e != nil {
		return zero, zero, e
	}
	if e := tx.QueryRow(ctx, `INSERT INTO salary_payments(user_id,salary_account_id,provider,environment,provider_payment_reference,provider_event_id,payment_origin,amount_kobo,currency_code,status,confirmed_at) VALUES($1,$2,'flutterwave','sandbox',$3,$4,$6,$5,'NGN','confirmed',NOW()) RETURNING id`, user, salary, ref, event, ev.AmountKobo, origin).Scan(&p); e != nil {
		return zero, zero, e
	}
	if _, e := tx.Exec(ctx, `INSERT INTO flutterwave_salary_evidence(salary_payment_id,charge_id,gross_kobo,fee_kobo,settled_kobo) VALUES($1,$2,$3,$4,$5)`, p, ev.ID, ev.AmountKobo, fee, net); e != nil {
		return zero, zero, e
	}
	if e := tx.QueryRow(ctx, `INSERT INTO transactions(user_id,reference,transaction_type,status,amount_kobo,fee_kobo,currency_code,description,source_description,destination_description,salary_payment_id,provider,provider_environment,provider_reference,completed_at) VALUES($1,$2,$7,'succeeded',$3,$4,'NGN','Flutterwave test salary: gross less provider fee','Flutterwave sandbox','Salary balance (net)',$5,'flutterwave','sandbox',$6,NOW()) RETURNING id`, user, "flw-pay-"+p.String(), ev.AmountKobo, fee, p, ref, kind).Scan(&t); e != nil {
		return zero, zero, e
	}
	if e := tx.QueryRow(ctx, `INSERT INTO ledger_journals(user_id,transaction_id,journal_reference,journal_type,currency_code,description) VALUES($1,$2,$3,'salary_receipt','NGN','Verified net Flutterwave sandbox settlement') RETURNING id`, user, t, "flw-journal-"+p.String()).Scan(&j); e != nil {
		return zero, zero, e
	}
	if _, e := tx.Exec(ctx, `INSERT INTO ledger_entries(journal_id,ledger_account_id,entry_sequence,entry_side,amount_kobo,currency_code) VALUES($1,$2,1,'debit',$4,'NGN'),($1,$3,2,'credit',$4,'NGN')`, j, c, b, net); e != nil {
		return zero, zero, e
	}
	if _, e := tx.Exec(ctx, `UPDATE ledger_journals SET status='posted',posted_at=NOW() WHERE id=$1`, j); e != nil {
		return zero, zero, e
	}
	if _, e := tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','flutterwave_sandbox_receipt','salary_payment',$1,jsonb_build_object('grossKobo',$2::bigint,'feeKobo',$3::bigint,'settledKobo',$4::bigint,'providerChargeId',$5::bigint))`, p, ev.AmountKobo, fee, net, ev.ID); e != nil {
		return zero, zero, e
	}
	return p, b, nil
}

// SQLSTATE identifies a database error category without exposing query values.
func flutterwaveSQLState(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return "none"
}
