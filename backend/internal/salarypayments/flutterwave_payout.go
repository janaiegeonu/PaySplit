package salarypayments

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
)

func beneficiaryAAD(user, dest uuid.UUID) []byte {
	return []byte("paysplit:beneficiary:v1:" + user.String() + ":" + dest.String())
}
func (f *FlutterwaveFlow) preparePayoutRules(ctx context.Context, tx pgx.Tx, user uuid.UUID, rules []splitRule) error {
	if f.PayoutEnc == nil {
		return nil
	}
	for i := range rules {
		r := &rules[i]
		if r.DestinationType != "beneficiary" {
			continue
		}
		dest, e := uuid.Parse(r.DestinationID)
		if e != nil {
			return e
		}
		var bank, provider, environment string
		var cipher []byte
		if e = tx.QueryRow(ctx, `SELECT bank_code,account_number_ciphertext,lookup_provider,lookup_environment FROM beneficiaries WHERE id=$1 AND user_id=$2 AND status='active' AND account_resolved_at IS NOT NULL`, dest, user).Scan(&bank, &cipher, &provider, &environment); e != nil {
			return e
		}
		if provider != "flutterwave" || environment != "test" {
			continue
		}
		plain, e := f.PayoutEnc.Decrypt(cipher, beneficiaryAAD(user, dest))
		if e != nil {
			return e
		}
		if !flutterwavesandbox.PayoutFixture(bank, string(plain)) {
			return ErrSplitState
		}
		r.PayoutBank = bank
		r.PayoutCipher = cipher
		r.PayoutCap = f.PayoutCap
	}
	return nil
}
func reservePayout(ctx context.Context, tx pgx.Tx, user, balance, execution, allocation, transaction uuid.UUID, a SplitAllocation, r splitRule) error {
	if a.Status != "pending_confirmation" || a.Requested <= 0 || a.Allocated != a.Requested || r.PayoutBank != "044" || a.FeeReserved != r.PayoutCap || len(r.PayoutCipher) == 0 {
		return ErrSplitState
	}
	total := a.Requested + a.FeeReserved
	var available bool
	if e := tx.QueryRow(ctx, `SELECT COALESCE(SUM(CASE WHEN e.entry_side='credit' THEN e.amount_kobo ELSE -e.amount_kobo END),0)>=$2 FROM ledger_entries e JOIN ledger_journals j ON j.id=e.journal_id AND j.status='posted' WHERE e.ledger_account_id=$1`, balance, total).Scan(&available); e != nil {
		return e
	}
	if !available {
		return ErrSplitFunds
	}
	if _, e := tx.Exec(ctx, `INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,user_id,currency_code) VALUES('beneficiary_payable:'||$1::uuid::text,'Sandbox beneficiary reserved funds','beneficiary_payable','liability','credit',$1,'NGN') ON CONFLICT(user_id,currency_code) WHERE account_role='beneficiary_payable' DO NOTHING`, user); e != nil {
		return e
	}
	var payable uuid.UUID
	if e := tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE user_id=$1 AND account_role='beneficiary_payable' AND status='active' AND currency_code='NGN' FOR UPDATE`, user).Scan(&payable); e != nil {
		return e
	}
	// A distinct internal transaction is required because journals have a unique transaction ID.
	rt := uuid.New()
	if _, e := tx.Exec(ctx, `INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo,currency_code,description,source_description,destination_description,split_execution_id,provider,provider_environment,completed_at) VALUES($1,$2,$3,'beneficiary_reservation','succeeded',$4,'NGN','Internal hold including maximum sandbox fee; not a completed payout','Salary balance','Reserved funds',$5,'flutterwave','sandbox',NOW())`, rt, user, "flw-hold-"+allocation.String(), total, execution); e != nil {
		return e
	}
	if e := payoutJournal(ctx, tx, user, rt, "beneficiary_reservation", payable, balance, total, 0, uuid.Nil); e != nil {
		return e
	}
	// Reference is created once. Fixture 0033 exercises confirmed failure, never a live payout.
	// The destination account remains encrypted using the existing beneficiary AAD.
	ref := "ps-flw-" + allocation.String() // suffix chosen and persisted before first provider request
	_, e := tx.Exec(ctx, `INSERT INTO flutterwave_payouts(allocation_id,user_id,transaction_id,reservation_transaction_id,salary_ledger_id,payable_ledger_id,bank_code,account_cipher,reference,amount_kobo,fee_cap_kobo) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, allocation, user, transaction, rt, balance, payable, r.PayoutBank, r.PayoutCipher, ref, a.Requested, a.FeeReserved)
	return e
}

// Debit source, credit destination; for settlement, credit any unused fee reserve back to salary.
func payoutJournal(ctx context.Context, tx pgx.Tx, user, t uuid.UUID, kind string, credit, debit uuid.UUID, total, release int64, salary uuid.UUID) error {
	if total <= 0 || release < 0 || release >= total {
		return ErrSplitState
	}
	j := uuid.New()
	if _, e := tx.Exec(ctx, `INSERT INTO ledger_journals(id,user_id,transaction_id,journal_reference,journal_type,currency_code,description) VALUES($1,$2,$3,$4,$5,'NGN','Flutterwave sandbox payout movement')`, j, user, t, "flw-journal-"+t.String(), kind); e != nil {
		return e
	}
	if _, e := tx.Exec(ctx, `INSERT INTO ledger_entries(journal_id,ledger_account_id,entry_sequence,entry_side,amount_kobo,currency_code) VALUES($1,$2,1,'debit',$4,'NGN'),($1,$3,2,'credit',$5,'NGN')`, j, debit, credit, total, total-release); e != nil {
		return e
	}
	if release > 0 {
		if _, e := tx.Exec(ctx, `INSERT INTO ledger_entries(journal_id,ledger_account_id,entry_sequence,entry_side,amount_kobo,currency_code) VALUES($1,$2,3,'credit',$3,'NGN')`, j, salary, release); e != nil {
			return e
		}
	}
	_, e := tx.Exec(ctx, `UPDATE ledger_journals SET status='posted',posted_at=NOW() WHERE id=$1`, j)
	return e
}

type payoutJob struct {
	ID, User, Allocation, Destination, Transaction, Salary, Payable, Execution uuid.UUID
	Bank, Ref, State                                                           string
	Cipher                                                                     []byte
	Amount, Cap                                                                int64
	ProviderID                                                                 *int64
}

const payoutSelect = `SELECT p.id,p.user_id,p.allocation_id,a.destination_id_snapshot,p.transaction_id,p.salary_ledger_id,p.payable_ledger_id,a.split_execution_id,p.bank_code,p.reference,p.state,p.account_cipher,p.amount_kobo,p.fee_cap_kobo,p.provider_id FROM flutterwave_payouts p JOIN split_allocations a ON a.id=p.allocation_id AND a.user_id=p.user_id AND a.transaction_id=p.transaction_id`

func scanPayout(row pgx.Row) (payoutJob, error) {
	var p payoutJob
	e := row.Scan(&p.ID, &p.User, &p.Allocation, &p.Destination, &p.Transaction, &p.Salary, &p.Payable, &p.Execution, &p.Bank, &p.Ref, &p.State, &p.Cipher, &p.Amount, &p.Cap, &p.ProviderID)
	return p, e
}
func (f *FlutterwaveFlow) processPayouts(ctx context.Context) {
	if f.PayoutEnc == nil {
		return
	}
	f.recoverPayoutEvent(ctx)
	// Lease known work; no POST is ever repeated after a committed submitting state.
	for i := 0; i < 5; i++ {
		var id uuid.UUID
		e := f.Pool.QueryRow(ctx, `WITH c AS(SELECT id FROM flutterwave_payouts WHERE state IN ('queued','submitted') AND retry_at<=NOW() ORDER BY retry_at,id LIMIT 1 FOR UPDATE SKIP LOCKED) UPDATE flutterwave_payouts p SET retry_at=NOW()+interval '2 minutes' FROM c WHERE p.id=c.id RETURNING p.id`).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return
		}
		if e != nil {
			log.Print("Flutterwave payout queue unavailable")
			return
		}
		p, e := scanPayout(f.Pool.QueryRow(ctx, payoutSelect+` WHERE p.id=$1`, id))
		if e == nil {
			if p.State == "queued" {
				e = f.submitPayout(ctx, p)
			} else if p.State == "submitted" && p.ProviderID != nil {
				e = f.verifyPayout(ctx, p, *p.ProviderID)
			}
		}
		if e != nil {
			log.Printf("Flutterwave payout deferred: id=%s error_type=%T", id, e)
		}
	}
}
func (f *FlutterwaveFlow) submitPayout(ctx context.Context, p payoutJob) error {
	plain, e := f.PayoutEnc.Decrypt(p.Cipher, beneficiaryAAD(p.User, p.Destination))
	if e != nil {
		return e
	}
	acct := string(plain)
	if !flutterwavesandbox.PayoutFixture(p.Bank, acct) {
		return ErrInvalid
	}
	quote, e := f.Client.PayoutFee(ctx, p.Amount)
	if e != nil {
		return e
	}
	if quote > p.Cap {
		return ErrConflict
	}
	tx, e := f.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	if _, e = flutterwaveAccount(ctx, tx, p.User); e != nil {
		return e
	}
	// Owner lock serializes eligibility changes and other financial operations.
	ref := flutterwavesandbox.PayoutReference(p.Allocation.String(), acct)
	tag, e := tx.Exec(ctx, `UPDATE flutterwave_payouts SET state='submitting',reference=$2 WHERE id=$1 AND state='queued'`, p.ID, ref)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	if _, e = tx.Exec(ctx, `INSERT INTO transfer_attempts(transaction_id,provider,environment,attempt_number,provider_idempotency_key,status) VALUES($1,'flutterwave','sandbox',1,$2,'initiated')`, p.Transaction, ref); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE transactions SET status='processing',updated_at=NOW() WHERE id=$1 AND status='pending'`, p.Transaction); e != nil {
		return e
	}
	if e = tx.Commit(ctx); e != nil {
		return e
	}
	response, e := f.Client.CreatePayout(ctx, ref, p.Bank, acct, p.Amount)
	if e != nil { // Provider may have accepted. Never retry POST automatically.
		_, _ = f.Pool.Exec(ctx, `WITH changed AS (UPDATE flutterwave_payouts SET state='uncertain' WHERE id=$1 AND state='submitting' RETURNING transaction_id), attempt AS (UPDATE transfer_attempts SET status='unknown' WHERE transaction_id IN (SELECT transaction_id FROM changed) RETURNING transaction_id) UPDATE transactions SET status='requires_reconciliation',updated_at=NOW() WHERE id IN(SELECT transaction_id FROM changed)`, p.ID)
		return e
	}
	tx, e = f.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	tag, e = tx.Exec(ctx, `UPDATE flutterwave_payouts SET state='submitted',provider_id=$2,retry_at=NOW() WHERE id=$1 AND state='submitting'`, p.ID, response.ID)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	if _, e = tx.Exec(ctx, `UPDATE transfer_attempts SET provider_reference=$2,status='pending' WHERE transaction_id=$1 AND attempt_number=1`, p.Transaction, fmt.Sprint(response.ID)); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (f *FlutterwaveFlow) verifyPayout(ctx context.Context, p payoutJob, id int64) error {
	plain, e := f.PayoutEnc.Decrypt(p.Cipher, beneficiaryAAD(p.User, p.Destination))
	if e != nil {
		return e
	}
	got, e := f.Client.Transfer(ctx, id)
	if e != nil {
		return e
	}
	ev, e := got.Match(p.Ref, p.Bank, string(plain), p.Amount)
	if e != nil {
		return e
	}
	if ev.Status == "NEW" || ev.Status == "PENDING" {
		return nil
	}
	if ev.FeeKobo > p.Cap || (ev.Status == "FAILED" && ev.FeeKobo != 0) {
		return ErrConflict
	}
	return f.finishPayout(ctx, p, ev)
}
func (f *FlutterwaveFlow) finishPayout(ctx context.Context, p payoutJob, ev flutterwavesandbox.Evidence) error {
	if !ev.ExpectedMatched || ev.Kind != "transfer" || ev.Environment != "test" || ev.Currency != "NGN" || ev.AmountKobo != p.Amount || ev.Reference != p.Ref || ev.ID <= 0 || ev.FeeKobo < 0 || ev.FeeKobo > p.Cap || (ev.Status != "SUCCESSFUL" && ev.Status != "FAILED") || (ev.Status == "FAILED" && ev.FeeKobo != 0) {
		return ErrConflict
	}
	tx, e := f.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	if e = finishPayoutTx(ctx, tx, p, ev); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func finishPayoutTx(ctx context.Context, tx pgx.Tx, p payoutJob, ev flutterwavesandbox.Evidence) error {
	if !ev.ExpectedMatched || ev.Kind != "transfer" || ev.Environment != "test" || ev.Currency != "NGN" || ev.AmountKobo != p.Amount || ev.Reference != p.Ref || ev.ID <= 0 || ev.FeeKobo < 0 || ev.FeeKobo > p.Cap || (ev.Status != "SUCCESSFUL" && ev.Status != "FAILED") || (ev.Status == "FAILED" && ev.FeeKobo != 0) {
		return ErrConflict
	}
	var e error
	// Do not require current KYC to settle an already-submitted obligation.
	var owner uuid.UUID
	if e = tx.QueryRow(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, p.User).Scan(&owner); e != nil {
		return e
	}
	fresh, e := scanPayout(tx.QueryRow(ctx, payoutSelect+` WHERE p.id=$1 FOR UPDATE OF p`, p.ID))
	if e != nil {
		return e
	}
	if fresh.State == "succeeded" || fresh.State == "failed" {
		return nil
	}
	if fresh.State != "submitted" || fresh.ProviderID == nil || *fresh.ProviderID != ev.ID || fresh.Ref != ev.Reference || fresh.Amount != ev.AmountKobo || fresh.Cap != p.Cap {
		return ErrConflict
	}
	p = fresh
	// Serialize cash before payable account to match receipt posting order.
	var cash uuid.UUID
	if e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE account_role='provider_cash' AND provider='flutterwave' AND provider_environment='sandbox' AND currency_code='NGN' AND status='active' FOR UPDATE`).Scan(&cash); e != nil {
		return e
	}
	var locked uuid.UUID
	for _, id := range []uuid.UUID{p.Salary, p.Payable} {
		if e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE id=$1 AND user_id=$2 AND status='active' FOR UPDATE`, id, p.User).Scan(&locked); e != nil {
			return e
		}
	}
	total := p.Amount + p.Cap
	var sufficient bool
	if e = tx.QueryRow(ctx, `SELECT COALESCE(SUM(CASE WHEN e.entry_side='credit' THEN e.amount_kobo ELSE -e.amount_kobo END),0)>=$2 FROM ledger_entries e JOIN ledger_journals j ON j.id=e.journal_id AND j.status='posted' WHERE e.ledger_account_id=$1`, p.Payable, total).Scan(&sufficient); e != nil {
		return e
	}
	if !sufficient {
		return ErrSplitFunds
	}
	// Confirm exact posted reservation for this obligation, not another payout's funds.
	var exact bool
	if e = tx.QueryRow(ctx, `SELECT count(*)=2 AND count(*) FILTER(WHERE le.ledger_account_id=$2 AND le.entry_side='debit' AND le.amount_kobo=$4)=1 AND count(*) FILTER(WHERE le.ledger_account_id=$3 AND le.entry_side='credit' AND le.amount_kobo=$4)=1 FROM flutterwave_payouts p JOIN ledger_journals j ON j.transaction_id=p.reservation_transaction_id AND j.user_id=p.user_id AND j.status='posted' AND j.journal_type='beneficiary_reservation' JOIN ledger_entries le ON le.journal_id=j.id WHERE p.id=$1`, p.ID, p.Salary, p.Payable, total).Scan(&exact); e != nil {
		return e
	}
	if !exact {
		return ErrSplitFunds
	}
	if ev.Status == "SUCCESSFUL" {
		if e = tx.QueryRow(ctx, `SELECT COALESCE(SUM(CASE WHEN le.entry_side='debit' THEN le.amount_kobo ELSE -le.amount_kobo END),0)>=$2 FROM ledger_entries le JOIN ledger_journals j ON j.id=le.journal_id AND j.status='posted' WHERE le.ledger_account_id=$1`, cash, p.Amount+ev.FeeKobo).Scan(&sufficient); e != nil {
			return e
		}
		if !sufficient {
			return ErrSplitFunds
		}
	}
	state, allocStatus := "succeeded", "successful"
	var reason any
	allocated := p.Amount
	if ev.Status == "SUCCESSFUL" {
		if e = payoutJournal(ctx, tx, p.User, p.Transaction, "beneficiary_settlement", cash, p.Payable, total, p.Cap-ev.FeeKobo, p.Salary); e != nil {
			return e
		}
	} else {
		state, allocStatus = "failed", "failed"
		reason = "provider_confirmed_failed"
		allocated = 0
		rt := uuid.New()
		if _, e = tx.Exec(ctx, `INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo,currency_code,description,source_description,destination_description,split_execution_id,provider,provider_environment,completed_at) VALUES($1,$2,$3,'refund','succeeded',$4,'NGN','Confirmed failed sandbox payout: reserved funds released','Reserved funds','Salary balance',$5,'flutterwave','sandbox',NOW())`, rt, p.User, "flw-release-"+p.Allocation.String(), total, p.Execution); e != nil {
			return e
		}
		if e = payoutJournal(ctx, tx, p.User, rt, "refund", p.Salary, p.Payable, total, 0, uuid.Nil); e != nil {
			return e
		}
	}
	if _, e = tx.Exec(ctx, `UPDATE transactions SET status=$2,fee_kobo=$3,provider_reference=$4,completed_at=NOW(),updated_at=NOW() WHERE id=$1`, p.Transaction, state, ev.FeeKobo, fmt.Sprint(ev.ID)); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE transfer_attempts SET status=$2,completed_at=NOW() WHERE transaction_id=$1 AND attempt_number=1`, p.Transaction, state); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE split_allocations SET status=$2,allocated_amount_kobo=$3,failure_reason=$4,updated_at=NOW() WHERE id=$1`, p.Allocation, allocStatus, allocated, reason); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE flutterwave_payouts SET state=$2,actual_fee_kobo=$3,completed_at=NOW() WHERE id=$1`, p.ID, state, ev.FeeKobo); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE split_executions x SET status=CASE WHEN EXISTS(SELECT 1 FROM split_allocations a WHERE a.split_execution_id=x.id AND a.status IN ('pending','pending_confirmation')) THEN 'processing' WHEN NOT EXISTS(SELECT 1 FROM split_allocations a WHERE a.split_execution_id=x.id AND a.status<>'successful') THEN 'successful' WHEN EXISTS(SELECT 1 FROM split_allocations a WHERE a.split_execution_id=x.id AND a.status='successful') THEN 'partially_completed' ELSE 'failed' END,completed_at=CASE WHEN EXISTS(SELECT 1 FROM split_allocations a WHERE a.split_execution_id=x.id AND a.status IN ('pending','pending_confirmation')) THEN NULL ELSE NOW() END,updated_at=NOW() WHERE x.id=$1`, p.Execution); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE provider_events SET processing_status='processed',processed_at=NOW() WHERE provider='flutterwave' AND environment='sandbox' AND event_type='transfer.completed' AND external_event_id=$1 AND signature_verified AND processing_status='received'`, fmt.Sprintf("transfer.completed:%d", ev.ID)); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','flutterwave_payout_finalized','transaction',$1,jsonb_build_object('providerId',$2::bigint,'state',$3::text,'feeKobo',$4::bigint))`, p.Transaction, ev.ID, state, ev.FeeKobo); e != nil {
		return e
	}
	return nil
}

// Signed transfer webhooks can recover a lost POST response. The provider ID
// is adopted only after a GET matches the immutable reference, bank, full
// decrypted destination and amount. Unbound events never create obligations.
func (f *FlutterwaveFlow) recoverPayoutEvent(ctx context.Context) {
	var event uuid.UUID
	var id int64
	e := f.Pool.QueryRow(ctx, `WITH c AS(SELECT id FROM provider_events WHERE provider='flutterwave' AND environment='sandbox' AND event_type='transfer.completed' AND signature_verified AND processing_status='received' AND provider_reference ~ '^[1-9][0-9]{0,17}$' AND external_event_id='transfer.completed:'||provider_reference AND (flutterwave_retry_at IS NULL OR flutterwave_retry_at<=NOW()) ORDER BY received_at LIMIT 1 FOR UPDATE SKIP LOCKED) UPDATE provider_events p SET flutterwave_retry_at=NOW()+interval '2 minutes' FROM c WHERE p.id=c.id RETURNING p.id,p.provider_reference::bigint`).Scan(&event, &id)
	if e != nil {
		return
	}
	got, e := f.Client.Transfer(ctx, id)
	if e != nil {
		return
	}
	p, e := scanPayout(f.Pool.QueryRow(ctx, payoutSelect+` WHERE p.reference=$1`, got.Ref))
	if errors.Is(e, pgx.ErrNoRows) {
		_, _ = f.Pool.Exec(ctx, `UPDATE provider_events SET processing_status='ignored',failure_reason='no_paysplit_payout_binding',processed_at=NOW() WHERE id=$1 AND processing_status='received'`, event)
		return
	}
	if e != nil {
		return
	}
	plain, e := f.PayoutEnc.Decrypt(p.Cipher, beneficiaryAAD(p.User, p.Destination))
	if e != nil {
		return
	}
	if _, e = got.Match(p.Ref, p.Bank, string(plain), p.Amount); e != nil {
		return
	}
	if p.State == "submitting" || p.State == "uncertain" {
		tx, e := f.Pool.Begin(ctx)
		if e != nil {
			return
		}
		defer rollback(tx)
		tag, e := tx.Exec(ctx, `UPDATE flutterwave_payouts SET state='submitted',provider_id=$2,retry_at=NOW() WHERE id=$1 AND state IN ('submitting','uncertain') AND provider_id IS NULL`, p.ID, id)
		if e != nil || tag.RowsAffected() != 1 {
			return
		}
		if _, e = tx.Exec(ctx, `UPDATE transfer_attempts SET provider_reference=$2,status='pending' WHERE transaction_id=$1 AND attempt_number=1`, p.Transaction, fmt.Sprint(id)); e != nil {
			return
		}
		if e = tx.Commit(ctx); e != nil {
			return
		}
	} else if p.ProviderID != nil && *p.ProviderID == id && (p.State == "succeeded" || p.State == "failed") {
		_, _ = f.Pool.Exec(ctx, `UPDATE provider_events SET processing_status='processed',processed_at=NOW() WHERE id=$1 AND processing_status='received'`, event)
	}
}
