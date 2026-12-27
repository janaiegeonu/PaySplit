package salarypayments

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
)

// Only new verified receipts that had no active rules at arrival are deferred.
// Existing completed cycles (even empty or failed ones) are never reopened.
func markManualAvailable(ctx context.Context, tx pgx.Tx, user, payment uuid.UUID) error {
	_, e := tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','hosted_manual_receipt_available','salary_payment',$1,jsonb_build_object('userId',$2::uuid::text))`, payment, user)
	return e
}

func (f *FlutterwaveFlow) hostedManualReview(ctx context.Context, tx pgx.Tx, user, payment uuid.UUID) (ManualReview, uuid.UUID, []splitRule, error) {
	var v ManualReview
	var balance uuid.UUID
	a, e := flutterwaveAccount(ctx, tx, user) // owner and account locks; checks KYC
	if e != nil {
		return v, balance, nil, e
	}
	var db string
	if e = tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil {
		return v, balance, nil, e
	}
	if db != "paysplit_assessment" {
		return v, balance, nil, ErrUnsafeEnvironment
	}
	var blocked bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM transactions WHERE user_id=$1 AND (provider IS DISTINCT FROM 'flutterwave' OR provider_environment IS DISTINCT FROM 'sandbox' OR status IN ('pending','processing','requires_reconciliation') OR transaction_type NOT IN ('salary_credit','admin_test_payin','wallet_allocation','beneficiary_transfer','beneficiary_reservation','refund'))) OR EXISTS(SELECT 1 FROM flutterwave_payin_runs WHERE salary_account_id=$2 AND state<>'processed')`, user, a.ID).Scan(&blocked)
	if e != nil {
		return v, balance, nil, e
	}
	if blocked {
		return v, balance, nil, ErrSplitFunds
	}
	var gross, net int64
	var ref string
	var journal uuid.UUID
	// Require verified and processed provider event, posted receipt, exact gross/net evidence, and a deliberate no-rules deferral.
	e = tx.QueryRow(ctx, `SELECT p.id,p.provider_payment_reference,z.gross_kobo,z.settled_kobo,j.id
 FROM salary_payments p JOIN flutterwave_salary_evidence z ON z.salary_payment_id=p.id
 JOIN provider_events ev ON ev.id=p.provider_event_id AND ev.provider='flutterwave' AND ev.environment='sandbox' AND ev.processing_status='processed' AND ((ev.signature_verified AND ev.event_type='charge.completed' AND ev.external_event_id='charge.completed:'||z.charge_id::text) OR (NOT ev.signature_verified AND ev.event_type='charge.api_reconciled' AND ev.external_event_id='charge.api_reconciled:'||z.charge_id::text AND EXISTS(SELECT 1 FROM flutterwave_payin_runs r WHERE r.salary_payment_id=p.id AND r.charge_id=z.charge_id AND r.user_id=p.user_id AND r.salary_account_id=p.salary_account_id AND r.state='processed' AND ev.sanitized_payload->>'runId'=r.id::text)))
 JOIN transactions t ON t.salary_payment_id=p.id AND t.user_id=p.user_id AND t.provider='flutterwave' AND t.provider_environment='sandbox' AND t.status='succeeded' AND t.currency_code='NGN' AND t.amount_kobo=z.gross_kobo AND t.fee_kobo=z.fee_kobo AND t.provider_reference=p.provider_payment_reference AND ((p.payment_origin='provider' AND t.transaction_type='salary_credit') OR (p.payment_origin='admin_sandbox' AND t.transaction_type='admin_test_payin'))
 JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=p.user_id AND j.status='posted' AND j.journal_type='salary_receipt' AND j.currency_code='NGN'
 WHERE p.user_id=$1 AND p.salary_account_id=$2 AND ($3::uuid IS NULL OR p.id=$3) AND p.provider='flutterwave' AND p.environment='sandbox' AND p.payment_origin IN ('provider','admin_sandbox') AND p.status='confirmed' AND p.confirmed_at IS NOT NULL AND p.currency_code='NGN' AND p.amount_kobo=z.gross_kobo AND p.provider_payment_reference='flw-charge-'||z.charge_id::text
 AND EXISTS(SELECT 1 FROM audit_logs l WHERE l.entity_id=p.id AND l.entity_type='salary_payment' AND l.action='hosted_manual_receipt_available' AND l.metadata->>'userId'=p.user_id::text)
 AND NOT EXISTS(SELECT 1 FROM split_execution_funding f WHERE f.salary_payment_id=p.id) AND NOT EXISTS(SELECT 1 FROM split_executions x WHERE x.salary_payment_id=p.id)
 ORDER BY p.received_at,p.id LIMIT 1 FOR UPDATE OF p`, user, a.ID, nullableUUID(payment)).Scan(&payment, &ref, &gross, &net, &journal)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, balance, nil, ErrNoManualFunds
	}
	if e != nil {
		return v, balance, nil, e
	}
	if gross > hostedReceiptMaxKobo || net <= 0 || net > gross {
		return v, balance, nil, ErrSplitState
	}
	e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE user_id=$1 AND salary_account_id=$2 AND account_role='salary_balance' AND account_type='liability' AND normal_side='credit' AND status='active' AND currency_code='NGN' FOR UPDATE`, user, a.ID).Scan(&balance)
	if e != nil {
		return v, balance, nil, e
	}
	var exact bool
	e = tx.QueryRow(ctx, `SELECT count(*)=2 AND count(*) FILTER(WHERE e.ledger_account_id=$2 AND e.entry_side='credit' AND e.amount_kobo=$3 AND e.currency_code='NGN')=1 AND count(*) FILTER(WHERE a.account_role='provider_cash' AND a.provider='flutterwave' AND a.provider_environment='sandbox' AND a.account_type='asset' AND a.normal_side='debit' AND a.currency_code='NGN' AND e.entry_side='debit' AND e.amount_kobo=$3 AND e.currency_code='NGN')=1 FROM ledger_entries e JOIN ledger_accounts a ON a.id=e.ledger_account_id WHERE e.journal_id=$1`, journal, balance, net).Scan(&exact)
	if e != nil {
		return v, balance, nil, e
	}
	if !exact {
		return v, balance, nil, ErrSplitFunds
	}
	posted, _, e := readPostedSalaryBalance(ctx, tx, user)
	if e != nil {
		return v, balance, nil, e
	}
	if posted == nil || *posted < net {
		return v, balance, nil, ErrSplitFunds
	}
	// Conservative aggregate check: all unclaimed net receipts must be covered.
	var untouched int64
	e = tx.QueryRow(ctx, `SELECT COALESCE(sum(z.settled_kobo),0)::bigint FROM salary_payments p JOIN flutterwave_salary_evidence z ON z.salary_payment_id=p.id WHERE p.user_id=$1 AND p.salary_account_id=$2 AND p.status='confirmed' AND p.provider='flutterwave' AND p.environment='sandbox' AND NOT EXISTS(SELECT 1 FROM split_execution_funding f WHERE f.salary_payment_id=p.id)`, user, a.ID).Scan(&untouched)
	if e != nil {
		return v, balance, nil, e
	}
	if untouched < net || *posted < untouched {
		return v, balance, nil, ErrSplitFunds
	}
	rules, e := loadSplitRules(ctx, tx, user)
	if e != nil {
		return v, balance, nil, e
	}
	if len(rules) == 0 {
		return v, balance, nil, ErrNoManualRules
	}
	if f.PayoutEnc == nil {
		for _, r := range rules {
			if r.DestinationType == "beneficiary" {
				return v, balance, nil, ErrHostedManualPayoutDisabled
			}
		}
	}
	if e = f.preparePayoutRules(ctx, tx, user, rules); e != nil {
		return v, balance, nil, e
	}
	plan, e := planSplitAvailable(gross, net, rules)
	if e != nil {
		return v, balance, nil, e
	}
	plan.ExecutionType = "manual"
	plan.SalaryPaymentID = payment.String()
	hash, e := manualHash(user, payment, balance, rules, plan)
	if e != nil {
		return v, balance, nil, e
	}
	return ManualReview{payment.String(), ref, hash, plan}, balance, rules, nil
}

var ErrHostedManualPayoutDisabled = errors.New("Sandbox beneficiary payouts are disabled; pause beneficiary rules or enable verified payout capability")

func (f *FlutterwaveFlow) hostedManualExecute(ctx context.Context, tx pgx.Tx, user, payment uuid.UUID, hash string) (SplitResult, error) {
	if user == uuid.Nil || payment == uuid.Nil || len(hash) != 64 {
		return SplitResult{}, ErrInvalid
	}
	if _, e := hex.DecodeString(hash); e != nil {
		return SplitResult{}, ErrInvalid
	}
	if _, e := flutterwaveAccount(ctx, tx, user); e != nil {
		return SplitResult{}, e
	}
	var execution uuid.UUID
	var previous string
	e := tx.QueryRow(ctx, `SELECT x.id,COALESCE((SELECT l.metadata->>'reviewHash' FROM audit_logs l WHERE l.entity_id=x.id AND l.entity_type='split_execution' AND l.action='flutterwave_sandbox_split' AND l.metadata->>'source'='hosted_customer_manual' LIMIT 1),'') FROM split_execution_funding f JOIN split_executions x ON x.id=f.execution_id AND x.user_id=f.user_id WHERE f.salary_payment_id=$1 AND f.user_id=$2`, payment, user).Scan(&execution, &previous)
	if e == nil {
		if previous != hash {
			return SplitResult{}, ErrReviewChanged
		}
		v, e := readSplit(ctx, tx, user, execution)
		if e != nil {
			return v, e
		}
		if v.ExecutionType != "manual" {
			return SplitResult{}, ErrReviewChanged
		}
		v.Replayed = true
		return v, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return SplitResult{}, e
	}
	v, balance, rules, e := f.hostedManualReview(ctx, tx, user, payment)
	if e != nil {
		return SplitResult{}, e
	}
	if v.ReviewHash != hash {
		return SplitResult{}, ErrReviewChanged
	}
	result, e := persistSplitProvider(ctx, tx, user, payment, balance, v.Estimate.PercentageBasis, v.Estimate.SalaryAmount, rules, v.Estimate, "manual", "hosted_customer_manual", hash, "flutterwave")
	if e != nil {
		return SplitResult{}, e
	}
	_, e = tx.Exec(ctx, `UPDATE flutterwave_payin_runs SET split_execution_id=$2::text::uuid WHERE salary_payment_id=$1 AND user_id=$3 AND state='processed' AND split_execution_id IS NULL`, payment, result.ID, user)
	if e != nil {
		return SplitResult{}, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id,metadata) VALUES('user',$1,'manual_split_confirmed','split_execution',$2::text::uuid,jsonb_build_object('salaryPaymentId',$3::uuid::text,'simulated',true,'provider','flutterwave'))`, user, result.ID, payment)
	return result, e
}

func (f *FlutterwaveFlow) RegisterHostedManualRoutes(router chi.Router, env, origin string, requireAuth func(http.Handler) http.Handler) error {
	if f == nil || !f.hostedAssessment || !f.HostedManual || !hostedassessment.Allowed(f.Pool, env) || router == nil || requireAuth == nil || origin == "" {
		return ErrUnsafeEnvironment
	}
	router.With(requireAuth).Get("/api/split-executions/manual/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(`{"enabled":true}`))
	})
	return registerManualHandlers(router, f.Pool, requireAuth, func(r *http.Request) bool {
		return len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == origin && r.Header.Get("Sec-Fetch-Site") != "cross-site"
	}, f.hostedManualReview, f.hostedManualExecute)
}
