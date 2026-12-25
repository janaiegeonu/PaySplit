package salarypayments

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
	"os"
	"strings"
	"testing"
	"time"
)

// Synthetic KYC evidence exists ONLY inside the rollback-only test transaction.
// It is not a way to approve a development or production customer.
func TestSyntheticSplitPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var db string
	if e = pool.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil || db != "paysplit_test" {
		t.Fatal("refusing to run outside paysplit_test", e)
	}
	tx, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer rollback(tx)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	user := func() uuid.UUID {
		t.Helper()
		u := uuid.New()
		suffix := strings.ReplaceAll(u.String(), "-", "")
		exec(`INSERT INTO users(id,public_id,first_name,last_name,email,password_hash,email_verified_at) VALUES($1,$2,'Synthetic','Receipt',$3,'test-only',NOW())`, u, "PAY"+suffix[:29], suffix+"@example.invalid")
		return u
	}
	u, other := user(), user()
	ref := "sim-" + uuid.NewString()
	if _, e = postInTx(ctx, tx, u, ref, 30000000); !errors.Is(e, kyc.ErrFinancialEligibilityRequired) {
		t.Fatal("unverified user accepted", e)
	}
	approveFixture := func(u uuid.UUID) {
		t.Helper()
		attempt, provider, identity := uuid.New(), uuid.New(), uuid.New()
		exec(`INSERT INTO user_profiles(user_id,country_code,phone_number) VALUES($1,'NG','+2348000000000')`, u)
		exec(`INSERT INTO kyc_cases(user_id,country_code,identity_type,provider,provider_reference,status,liveness_status,reviewed_at) VALUES($1,'NG','bvn','bytid',$2,'approved','passed',NOW())`, u, provider.String())
		exec(`INSERT INTO kyc_attempts(id,user_id,country_code,identity_type,provider,environment,reference,provider_request_id,status,provider_status,provider_outcome,identity_status,face_match_status,liveness_status,completed_at,identity_verification_id,account_match_status,account_match_checked_at,account_match_identity_version) VALUES($1,$2,'NG','bvn','bytid','test',$3,$4,'completed','completed','verified','verified','matched','passed',NOW(),$5,'matched',NOW(),1)`, attempt, u, "fixture-"+attempt.String(), provider.String(), identity)
		exec(`UPDATE kyc_cases SET current_attempt_id=$2 WHERE user_id=$1`, u, attempt)
	}
	approveFixture(u)
	approveFixture(other)
	if _, e = postInTx(ctx, tx, u, ref, 30000000); !errors.Is(e, ErrUnavailable) {
		t.Fatal("missing account accepted", e)
	}
	account := func(u uuid.UUID) {
		t.Helper()
		a := uuid.New()
		exec(`INSERT INTO salary_accounts(id,user_id,provider,environment,provider_account_id,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,currency_code,status,provisioned_at) VALUES($1,$2,'local_sandbox','test',$3,'Test only',decode('00','hex'),'0001','PaySplit Simulator','SIMULATOR','NGN','provisioned',NOW())`, a, u, "local-salary-"+a.String())
	}
	account(u)
	account(other)

	// The existing receipt function and engine are exercised on the same rollback-only database fixtures.
	run := func(u, payment uuid.UUID) (SplitResult, error) {
		t.Helper()
		sp, e := tx.Begin(ctx)
		if e != nil {
			return SplitResult{}, e
		}
		defer sp.Rollback(context.Background())
		v, e := splitInTx(ctx, sp, u, payment)
		if e != nil {
			return SplitResult{}, e
		}
		return v, sp.Commit(ctx)
	}
	wallet := func(name string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		exec(`INSERT INTO wallets(id,user_id,name,category) VALUES($1,$2,$3,'savings')`, id, u, name)
		return id
	}
	fixed := func(w uuid.UUID, name string, amount int64, priority int16, state string) {
		t.Helper()
		exec(`INSERT INTO split_rules(user_id,name,destination_type,wallet_id,allocation_type,fixed_amount_kobo,priority,status,activated_at) VALUES($1,$2,'wallet',$3,'fixed',$4,$5,$6::text,CASE WHEN $6::text='active' THEN NOW() ELSE NULL END)`, u, name, w, amount, priority, state)
	}
	percentage := func(w uuid.UUID, name string, points int32, priority int16) {
		t.Helper()
		exec(`INSERT INTO split_rules(user_id,name,destination_type,wallet_id,allocation_type,percentage_basis_points,priority,status,activated_at) VALUES($1,$2,'wallet',$3,'percentage',$4,$5,'active',NOW())`, u, name, w, points, priority)
	}
	emergency, rent, bills, education, paused := wallet("Emergency"), wallet("Rent"), wallet("Bills"), wallet("Education"), wallet("Paused")
	percentage(emergency, "Emergency", 1000, 1)
	beneficiary := uuid.New()
	exec(`INSERT INTO beneficiaries(id,user_id,name,category,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,lookup_provider,lookup_environment,account_resolved_at) VALUES($1,$2,'Test recipient','family','QA TEST',decode('00','hex'),'0001','Zenith Bank','057','paystack','test',NOW())`, beneficiary, u)
	exec(`INSERT INTO split_rules(user_id,name,destination_type,beneficiary_id,allocation_type,fixed_amount_kobo,priority,status,activated_at) VALUES($1,'Family','beneficiary',$2,'fixed',2500000,2,'active',NOW())`, u, beneficiary)
	fixed(rent, "Rent", 50000000, 3, "active")
	percentage(bills, "Bills", 1500, 4)
	percentage(education, "Education", 500, 4)
	fixed(paused, "Paused", 1, 1, "paused")
	receipt, e := postInTx(ctx, tx, u, ref, 30000000)
	if e != nil {
		t.Fatal(e)
	}
	payment := uuid.MustParse(receipt.ID)
	if _, e = run(other, payment); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("cross-user payment accepted", e)
	}
	// A pending transaction must block funds before any split record is created.
	pending := uuid.New()
	exec(`INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo) VALUES($1,$2,$3,'wallet_to_salary','pending',1)`, pending, u, "pending-"+pending.String())
	if _, e = run(u, payment); !errors.Is(e, ErrSplitFunds) {
		t.Fatal("pending movement accepted", e)
	}
	exec(`UPDATE transactions SET status='failed' WHERE id=$1`, pending)
	v, e := run(u, payment)
	if e != nil {
		t.Fatal("split failed", e)
	}
	if v.Replayed || v.Status != "partially_completed" || v.WalletTotal != 9000000 || v.Remaining != 21000000 || v.BeneficiaryTotal != 0 || len(v.Allocations) != 5 {
		t.Fatalf("incorrect result %+v", v)
	}
	want := []string{"successful", "failed", "skipped_insufficient_funds", "successful", "successful"}
	for i, a := range v.Allocations {
		if a.Status != want[i] || a.Order != i+1 {
			t.Fatal("allocation order/status", a)
		}
	}
	if v.Allocations[1].Reason == nil || *v.Allocations[1].Reason != "beneficiary_payout_not_enabled" || v.Allocations[2].AvailableBefore != 27000000 {
		t.Fatal("incorrect failure evidence")
	}
	// Replaying after rules change must return the historical split, not recalculate it.
	exec(`UPDATE split_rules SET status='paused' WHERE user_id=$1 AND wallet_id=$2`, u, emergency)
	replay, e := run(u, payment)
	if e != nil || !replay.Replayed || replay.ID != v.ID || replay.WalletTotal != v.WalletTotal {
		t.Fatal("replay failed", e)
	}
	var n int
	var balance int64
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM split_executions WHERE salary_payment_id=$1`, payment).Scan(&n); e != nil || n != 1 {
		t.Fatal("duplicate execution", e, n)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM transactions WHERE split_execution_id=$1::text::uuid`, v.ID).Scan(&n); e != nil || n != 3 {
		t.Fatal("wrong transaction count", e, n)
	}
	balanceFor := func(role string, w uuid.UUID) int64 {
		t.Helper()
		var b int64
		if e := tx.QueryRow(ctx, `SELECT COALESCE(SUM(CASE WHEN le.entry_side='credit' THEN le.amount_kobo ELSE -le.amount_kobo END),0)::bigint FROM ledger_accounts a JOIN ledger_entries le ON le.ledger_account_id=a.id JOIN ledger_journals j ON j.id=le.journal_id WHERE a.user_id=$1 AND a.account_role=$2::text AND ($3::uuid IS NULL OR a.wallet_id=$3) AND j.status='posted'`, u, role, func() any {
			if w == uuid.Nil {
				return nil
			}
			return w
		}()).Scan(&b); e != nil {
			t.Fatal(e)
		}
		return b
	}
	balance = balanceFor("salary_balance", uuid.Nil)
	if balance != 21000000 || balanceFor("wallet_balance", emergency) != 3000000 || balanceFor("wallet_balance", bills) != 4500000 || balanceFor("wallet_balance", education) != 1500000 || balanceFor("wallet_balance", rent) != 0 || balanceFor("wallet_balance", paused) != 0 {
		t.Fatal("incorrect ledger balances", balance)
	}
	// A second receipt must use its own original amount, not the previous remainder.
	second, e := postInTx(ctx, tx, u, "sim-"+uuid.NewString(), 10000000)
	if e != nil {
		t.Fatal(e)
	}
	v2, e := run(u, uuid.MustParse(second.ID))
	if e != nil || v2.WalletTotal != 2000000 || v2.Remaining != 8000000 {
		t.Fatal("second cycle incorrect", v2, e)
	}
	if balanceFor("salary_balance", uuid.Nil) != 29000000 {
		t.Fatal("incorrect cumulative salary balance")
	}
	// No active rules records a one-time, no-op execution, without moving money.
	exec(`UPDATE split_rules SET status='paused' WHERE user_id=$1 AND status='active'`, u)
	third, e := postInTx(ctx, tx, u, "sim-"+uuid.NewString(), 100)
	if e != nil {
		t.Fatal(e)
	}
	v3, e := run(u, uuid.MustParse(third.ID))
	if e != nil || !v3.NoApplicableRules || v3.Status != "successful" || v3.Remaining != 100 {
		t.Fatal("no-op execution incorrect", v3, e)
	}
	if _, e = readSplit(ctx, tx, other, uuid.MustParse(v.ID)); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("cross-user history accepted", e)
	}
	// Manual review cannot use already processed remainder.
	if _, _, _, e = manualReviewInTx(ctx, tx, u, uuid.Nil); !errors.Is(e, ErrNoManualFunds) {
		t.Fatal("processed funds offered", e)
	}
	exec(`UPDATE split_rules SET status='active',activated_at=NOW() WHERE user_id=$1 AND wallet_id=$2`, u, bills)
	fourth, e := postInTx(ctx, tx, u, "sim-"+uuid.NewString(), 10000000)
	if e != nil {
		t.Fatal(e)
	}
	manualPayment := uuid.MustParse(fourth.ID)
	review, _, _, e := manualReviewInTx(ctx, tx, u, uuid.Nil)
	if e != nil || review.PaymentID != fourth.ID || review.Estimate.WalletTotal != 1500000 {
		t.Fatal("manual review", review, e)
	}
	exec(`UPDATE split_rules SET priority=5 WHERE user_id=$1 AND wallet_id=$2`, u, bills)
	if _, e = manualExecuteInTx(ctx, tx, u, manualPayment, review.ReviewHash); !errors.Is(e, ErrReviewChanged) {
		t.Fatal("stale review accepted", e)
	}
	review, _, _, e = manualReviewInTx(ctx, tx, u, uuid.Nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = manualExecuteInTx(ctx, tx, other, manualPayment, review.ReviewHash); !errors.Is(e, ErrNoManualFunds) {
		t.Fatal("foreign receipt accepted", e)
	}
	mv, e := manualExecuteInTx(ctx, tx, u, manualPayment, review.ReviewHash)
	if e != nil || mv.ExecutionType != "manual" || mv.WalletTotal != 1500000 || mv.Remaining != 8500000 {
		t.Fatal("manual outcome", mv, e)
	}
	again, e := manualExecuteInTx(ctx, tx, u, manualPayment, review.ReviewHash)
	if e != nil || !again.Replayed || again.ID != mv.ID {
		t.Fatal("manual retry", again, e)
	}
	auto, e := run(u, manualPayment)
	if e != nil || !auto.Replayed || auto.ID != mv.ID || auto.ExecutionType != "manual" {
		t.Fatal("automatic duplicate", auto, e)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM split_execution_funding WHERE salary_payment_id=$1`, manualPayment).Scan(&n); e != nil || n != 1 {
		t.Fatal("duplicate funding", n, e)
	}
	if balanceFor("salary_balance", uuid.Nil) != 37500100 {
		t.Fatal("manual balance incorrect")
	}
	// Manual execution must appear in notifications under its stable event ID.
	var eventCount int
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM local_notification_events WHERE user_id=$1 AND event_id='split:'||$2::text AND salary_payment_id=$3`, u, mv.ID, manualPayment).Scan(&eventCount); e != nil || eventCount != 1 {
		t.Fatal("manual notification missing", eventCount, e)
	}
	// DB-level duplicate funding must be rejected, even if a writer bypasses the app.
	sp, e := tx.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	_, e = sp.Exec(ctx, `INSERT INTO split_execution_funding(execution_id,user_id,salary_payment_id,funded_amount_kobo) VALUES($1::text::uuid,$2,$3,10000000)`, v.ID, u, manualPayment)
	_ = sp.Rollback(ctx)
	if e == nil {
		t.Fatal("duplicate funding accepted by DB")
	}
	// Automatic receipt after a manual execution must still work.
	fifth, e := postInTx(ctx, tx, u, "sim-"+uuid.NewString(), 100000)
	if e != nil {
		t.Fatal(e)
	}
	later, e := run(u, uuid.MustParse(fifth.ID))
	if e != nil || later.ExecutionType != "automatic" || later.WalletTotal != 15000 {
		t.Fatal("auto after manual", later, e)
	}
	// Force deferred ledger checks before rolling back every fixture.
	exec(`SET CONSTRAINTS ALL IMMEDIATE`)
	t.Log("Priority, original percentage basis, failed beneficiary, insufficient funds, ledger balances, receipt replay, second cycle, no-op, ownership and deferred constraints verified; rolling back fixtures")
}
