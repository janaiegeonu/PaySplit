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
func TestSyntheticReceiptPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	// Savepoint mirrors atomic transaction behavior; outer tx always rolls back fixtures.
	post := func(u uuid.UUID, ref string, n int64) (Receipt, error) {
		sp, e := tx.Begin(ctx)
		if e != nil {
			return Receipt{}, e
		}
		defer sp.Rollback(context.Background())
		r, e := postInTx(ctx, sp, u, ref, n)
		if e != nil {
			return Receipt{}, e
		}
		return r, sp.Commit(ctx)
	}
	first, e := post(u, ref, 30000000)
	if e != nil || first.Replayed || first.Status != "confirmed" || !first.Simulated {
		t.Fatal("receipt failed", e)
	}
	replay, e := post(u, ref, 30000000)
	if e != nil || !replay.Replayed || replay.ID != first.ID || replay.JournalID != first.JournalID {
		t.Fatal("replay failed", e)
	}
	if _, e = post(u, ref, 31000000); !errors.Is(e, ErrConflict) {
		t.Fatal("amount conflict accepted", e)
	}
	if _, e = post(other, ref, 30000000); !errors.Is(e, ErrConflict) {
		t.Fatal("cross-user reference accepted", e)
	}
	var count int
	var debit, credit int64
	if e = tx.QueryRow(ctx, `SELECT count(*),COALESCE(SUM(e.amount_kobo) FILTER(WHERE e.entry_side='debit'),0)::bigint,COALESCE(SUM(e.amount_kobo) FILTER(WHERE e.entry_side='credit'),0)::bigint FROM ledger_entries e JOIN ledger_journals j ON j.id=e.journal_id WHERE j.id=$1::text::uuid AND j.status='posted'`, first.JournalID).Scan(&count, &debit, &credit); e != nil || count != 2 || debit != 30000000 || credit != 30000000 {
		t.Fatal("journal mismatch", e, count, debit, credit)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM salary_payments WHERE user_id=$1`, u).Scan(&count); e != nil || count != 1 {
		t.Fatal("duplicate receipts", e)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE entity_id=$1::text::uuid AND action='local_sandbox_payin'`, first.ID).Scan(&count); e != nil || count != 1 {
		t.Fatal("audit mismatch", e)
	}
	// Force deferred ledger balance constraints to execute before the rollback.
	exec(`SET CONSTRAINTS ALL IMMEDIATE`)
	// Freeze salary ledger account, then verify the failed receipt leaves no new financial records.
	exec(`UPDATE ledger_accounts SET status='frozen' WHERE user_id=$1 AND account_role='salary_balance'`, u)
	if _, e = post(u, "sim-"+uuid.NewString(), 1); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("frozen ledger account accepted", e)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM salary_payments WHERE user_id=$1`, u).Scan(&count); e != nil || count != 1 {
		t.Fatal("failed receipt persisted", e)
	}
	t.Log("Synthetic receipt, eligibility, missing/frozen account, replay, conflicting reference, balanced journal and audit verified; rolling back fixtures")
}
