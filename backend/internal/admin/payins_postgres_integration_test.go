package admin

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"time"
)

// Test only in paysplit_test; all fixtures are rolled back.
func TestAdminPayinPostgres(t *testing.T) {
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
	unverified := user()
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
	account := func(u uuid.UUID) {
		t.Helper()
		a := uuid.New()
		exec(`INSERT INTO salary_accounts(id,user_id,provider,environment,provider_account_id,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,currency_code,status,provisioned_at) VALUES($1,$2,'local_sandbox','test',$3,'Test only',decode('00','hex'),'0001','PaySplit Simulator','SIMULATOR','NGN','provisioned',NOW())`, a, u, "local-salary-"+a.String())
	}
	account(u)
	account(other)

	adminID := uuid.New()
	tokenHash := hashToken("fixture-admin-" + adminID.String())
	exec(`INSERT INTO admin_accounts(id,email,first_name,last_name,password_hash) VALUES($1,$2,'Fixture','Admin','test-only')`, adminID, adminID.String()+"@example.invalid")
	exec(`INSERT INTO admin_sessions(admin_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')`, adminID, tokenHash)
	if _, e = payinActor(ctx, tx, tokenHash, false); !errors.Is(e, ErrPayinDisabled) {
		t.Fatal("disabled accepted", e)
	}
	if _, e = payinActor(ctx, tx, tokenHash, true); !errors.Is(e, ErrPayinForbidden) {
		t.Fatal("observer accepted", e)
	}
	exec(`UPDATE admin_accounts SET can_initiate_payins=true WHERE id=$1`, adminID)
	a, e := payinActor(ctx, tx, tokenHash, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = payinActor(ctx, tx, hashToken("customer"), true); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("customer accepted", e)
	}
	in := PayinInput{UserID: unverified.String(), RequestID: uuid.NewString(), AmountKobo: 30000000}
	if _, e = previewInTx(ctx, tx, a, in); !errors.Is(e, ErrPayinIneligible) {
		t.Fatal("unverified accepted", e)
	}
	in.UserID = u.String()
	wallet := uuid.New()
	rule := uuid.New()
	exec(`INSERT INTO wallets(id,user_id,name,category) VALUES($1,$2,'Admin test wallet','savings')`, wallet, u)
	exec(`INSERT INTO split_rules(id,user_id,name,destination_type,wallet_id,allocation_type,percentage_basis_points,priority,status,activated_at) VALUES($1,$2,'Savings','wallet',$3,'percentage',1000,1,'active',now())`, rule, u, wallet)
	v, e := previewInTx(ctx, tx, a, in)
	if e != nil {
		t.Fatal(e)
	}
	if v.Preview.EstimatedSplit.WalletTotal != 3000000 || v.Preview.EstimatedSplit.Remaining != 27000000 {
		t.Fatal("bad preview", v)
	}
	in.Confirm = true
	in.ReviewHash = v.ReviewHash
	// Savepoints ensure rejected requests roll back just as real HTTP transactions do.
	run := func(in PayinInput) (payinResult, bool, error) {
		t.Helper()
		sp, e := tx.Begin(ctx)
		if e != nil {
			return payinResult{}, false, e
		}
		defer sp.Rollback(context.Background())
		v, b, e := executePayinInTx(ctx, sp, a, in)
		if e != nil {
			return v, b, e
		}
		return v, b, sp.Commit(ctx)
	}
	exec(`UPDATE split_rules SET percentage_basis_points=2000 WHERE id=$1`, rule)
	if _, _, e = run(in); !errors.Is(e, ErrPayinConflict) {
		t.Fatal("stale review accepted", e)
	}
	v, e = previewInTx(ctx, tx, a, in)
	if e != nil {
		t.Fatal(e)
	}
	in.ReviewHash = v.ReviewHash
	pending := uuid.New()
	exec(`INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo) VALUES($1,$2,$3,'wallet_to_salary','pending',1)`, pending, u, "pending-"+pending.String())
	if _, _, e = run(in); !errors.Is(e, ErrPayinUnavailable) {
		t.Fatal("pending movement accepted", e)
	}
	var n int
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM salary_payments WHERE user_id=$1`, u).Scan(&n); e != nil || n != 0 {
		t.Fatal("failed split left receipt", e, n)
	}
	exec(`UPDATE transactions SET status='failed' WHERE id=$1`, pending)
	first, replayed, e := run(in)
	if e != nil || replayed || first.Split.WalletTotal != 6000000 || first.Split.Remaining != 24000000 || first.Receipt.Status != "confirmed" {
		t.Fatal("admin execution failed", e, first)
	}
	// Historical replay still works after a rule change; no new credits.
	exec(`UPDATE split_rules SET status='paused' WHERE id=$1`, rule)
	again, replayed, e := run(in)
	if e != nil || !replayed || !again.Replayed || again.ID != first.ID || again.Receipt.ID != first.Receipt.ID || again.Split.ID != first.Split.ID {
		t.Fatal("replay failed", e)
	}
	conflict := in
	conflict.AmountKobo++
	if _, _, e = run(conflict); !errors.Is(e, ErrPayinConflict) {
		t.Fatal("amount conflict accepted", e)
	}
	conflict = in
	conflict.UserID = other.String()
	if _, _, e = run(conflict); !errors.Is(e, ErrPayinConflict) {
		t.Fatal("owner conflict accepted", e)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM admin_payin_runs WHERE admin_id=$1`, adminID).Scan(&n); e != nil || n != 1 {
		t.Fatal("duplicate run", e, n)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM salary_payments WHERE user_id=$1`, u).Scan(&n); e != nil || n != 1 {
		t.Fatal("duplicate receipt", e, n)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_id=$1 AND actor_type='admin' AND action='admin_synthetic_payin' AND entity_id=$2::text::uuid`, adminID, first.ID).Scan(&n); e != nil || n != 1 {
		t.Fatal("actor audit missing", e, n)
	}
	var balance int64
	if e = tx.QueryRow(ctx, `SELECT COALESCE(sum(CASE WHEN le.entry_side='credit' THEN le.amount_kobo ELSE -le.amount_kobo END),0)::bigint FROM ledger_entries le JOIN ledger_journals j ON j.id=le.journal_id JOIN ledger_accounts a ON a.id=le.ledger_account_id WHERE a.wallet_id=$1 AND j.status='posted'`, wallet).Scan(&balance); e != nil || balance != 6000000 {
		t.Fatal("wallet balance", e, balance)
	}
	exec(`SET CONSTRAINTS ALL IMMEDIATE`)
	exec(`UPDATE admin_accounts SET can_initiate_payins=false WHERE id=$1`, adminID)
	if _, e = payinActor(ctx, tx, tokenHash, true); !errors.Is(e, ErrPayinForbidden) {
		t.Fatal("revoked permission accepted", e)
	}
	t.Log("Admin permission, KYC, stale review, atomic rollback, one receipt/split, replay, actor audit and ledger constraints verified; rolling back fixtures")
}
