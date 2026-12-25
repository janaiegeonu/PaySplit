package wallets

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// All fixtures live in a rolled-back transaction on the dedicated test DB.
// No provider calls or application financial execution are involved.
func TestWalletLedgerPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal("test database configuration failed")
	}
	defer pool.Close()
	var database string
	if err = pool.QueryRow(ctx, "SELECT current_database()").Scan(&database); err != nil || database != "paysplit_test" {
		t.Fatal("refusing to run outside paysplit_test")
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	queryID := func(q string, args ...any) string {
		t.Helper()
		var id string
		if err := tx.QueryRow(ctx, q, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	user := func() string {
		return queryID(`INSERT INTO users(public_id,first_name,last_name,email,password_hash)
 VALUES (replace(gen_random_uuid()::text,'-',''),'Wallet','Test',gen_random_uuid()::text||'@example.invalid','test-placeholder') RETURNING id::text`)
	}
	owner, other := user(), user()
	newWallet := func(user string) string {
		return queryID(`INSERT INTO wallets(user_id,name,category,target_amount_kobo) VALUES($1::text::uuid,'Test wallet','savings',50000000) RETURNING id::text`, user)
	}
	wallet, foreign := newWallet(owner), newWallet(other)
	account := queryID(`SELECT id::text FROM ledger_accounts WHERE wallet_id=$1::text::uuid AND user_id=$2::text::uuid AND account_role='wallet_balance'`, wallet, owner)
	exec(`INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,user_id,wallet_id,currency_code)
 SELECT 'wallet_balance:'||id::text,name||' Balance','wallet_balance','liability','credit',user_id,id,'NGN' FROM wallets WHERE id=$1::text::uuid
 ON CONFLICT(wallet_id) WHERE account_role='wallet_balance' DO NOTHING`, wallet)
	if got := queryID(`SELECT id::text FROM ledger_accounts WHERE wallet_id=$1::text::uuid AND account_role='wallet_balance'`, wallet); got != account {
		t.Fatal("wallet ledger account changed")
	}
	check := func(balance, allocated, moved, progress int64) {
		t.Helper()
		r, err := readWalletFinancials(ctx, tx, owner, wallet)
		if err != nil {
			t.Fatal(err)
		}
		v, err := BuildFinancialView(owner, wallet, r)
		if err != nil {
			t.Fatal(err)
		}
		if v.PostedBalanceKobo == nil || *v.PostedBalanceKobo != balance || v.TotalAllocatedKobo == nil || *v.TotalAllocatedKobo != allocated || v.TotalMovedBackKobo == nil || *v.TotalMovedBackKobo != moved || v.TargetProgressBasisPoints == nil || *v.TargetProgressBasisPoints != progress || v.AvailableBalanceKobo != nil || v.PendingOutgoingKobo != nil || v.BalanceStatus != "posted_only" {
			t.Fatalf("unexpected financial snapshot: %+v", v)
		}
	}
	check(0, 0, 0, 0)
	if _, err := readWalletFinancials(ctx, tx, other, wallet); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign wallet access was not rejected", err)
	}
	if _, err := readWalletFinancials(ctx, tx, owner, foreign); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign wallet access was not rejected", err)
	}
	salary := queryID(`INSERT INTO salary_accounts(user_id,provider,provider_account_id,account_name,account_number_ciphertext,account_number_last4,bank_name,currency_code,status,provisioned_at,environment)
 VALUES($1::text::uuid,'wallet-test',gen_random_uuid()::text,'Fixture',decode('00','hex'),'0001','Fixture bank','NGN','provisioned',now(),'test') RETURNING id::text`, owner)
	salaryLedger := queryID(`INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,user_id,salary_account_id,currency_code)
 VALUES('salary_balance:'||$1::text,'Fixture salary','salary_balance','liability','credit',$2::text::uuid,$1::text::uuid,'NGN') RETURNING id::text`, salary, owner)
	cash := queryID(`INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,provider,provider_environment,currency_code)
 VALUES('wallet-fixture:'||gen_random_uuid()::text,'Fixture cash','provider_cash','asset','debit','wallet-fixture:'||gen_random_uuid()::text,'sandbox','NGN') RETURNING id::text`)
	payment := queryID(`INSERT INTO salary_payments(user_id,salary_account_id,provider,environment,provider_payment_reference,amount_kobo,status,confirmed_at)
 VALUES($1::text::uuid,$2::text::uuid,'wallet-test','sandbox',gen_random_uuid()::text,20000000,'confirmed',now()) RETURNING id::text`, owner, salary)
	receipt := queryID(`INSERT INTO transactions(user_id,reference,transaction_type,status,amount_kobo,salary_payment_id)
 VALUES($1::text::uuid,gen_random_uuid()::text,'salary_credit','succeeded',20000000,$2::text::uuid) RETURNING id::text`, owner, payment)
	journal := func(transaction, kind, debit, credit string, n int64, posted bool) {
		t.Helper()
		j := queryID(`INSERT INTO ledger_journals(user_id,transaction_id,journal_reference,journal_type) VALUES($1::text::uuid,$2::text::uuid,gen_random_uuid()::text,$3) RETURNING id::text`, owner, transaction, kind)
		exec(`INSERT INTO ledger_entries(journal_id,ledger_account_id,entry_sequence,entry_side,amount_kobo) VALUES($1::text::uuid,$2::text::uuid,1,'debit',$4),($1::text::uuid,$3::text::uuid,2,'credit',$4)`, j, debit, credit, n)
		if posted {
			exec(`UPDATE ledger_journals SET status='posted',posted_at=now() WHERE id=$1::text::uuid`, j)
		}
	}
	journal(receipt, "salary_receipt", cash, salaryLedger, 20000000, true)
	execution := queryID(`INSERT INTO split_executions(user_id,execution_type,percentage_basis_kobo,eligible_amount_kobo) VALUES($1::text::uuid,'manual',20000000,20000000) RETURNING id::text`, owner)
	allocation := func(n int64, status string) string {
		return queryID(`INSERT INTO transactions(user_id,reference,transaction_type,status,amount_kobo,split_execution_id) VALUES($1::text::uuid,gen_random_uuid()::text,'wallet_allocation',$2,$3,$4::text::uuid) RETURNING id::text`, owner, status, n, execution)
	}
	journal(allocation(15000000, "succeeded"), "wallet_allocation", salaryLedger, account, 15000000, true)
	journal(allocation(1000000, "pending"), "wallet_allocation", salaryLedger, account, 1000000, false)
	check(15000000, 15000000, 0, 3000)
	move := queryID(`INSERT INTO transactions(user_id,reference,transaction_type,status,amount_kobo) VALUES($1::text::uuid,gen_random_uuid()::text,'wallet_to_salary','succeeded',2500000) RETURNING id::text`, owner)
	journal(move, "wallet_to_salary", account, salaryLedger, 2500000, true)
	// Run the actual deferred balance checks before rolling back.
	exec(`SET CONSTRAINTS ALL IMMEDIATE`)
	check(12500000, 15000000, 2500000, 2500)
	activity, err := readActivity(ctx, tx, owner, wallet, 10, 0)
	if err != nil || len(activity.Entries) != 3 || activity.LinkedSplitRule != nil || activity.HasMore {
		t.Fatal("expected three wallet journals", err)
	}
	var postedCredits, postedDebits int64
	var drafts int
	for _, entry := range activity.Entries {
		if entry.JournalStatus == "posted" {
			postedCredits += entry.CreditKobo
			postedDebits += entry.DebitKobo
		} else if entry.JournalStatus == "draft" {
			drafts++
		}
	}
	if postedCredits != 15000000 || postedDebits != 2500000 || drafts != 1 {
		t.Fatal("incorrect wallet activity totals")
	}
	paged, err := readActivity(ctx, tx, owner, wallet, 1, 0)
	if err != nil || len(paged.Entries) != 1 || !paged.HasMore {
		t.Fatal("incorrect wallet activity pagination", err)
	}

	list, err := listWalletFinancials(ctx, tx, owner, 10, 0)
	if err != nil || len(list) != 1 || list[0].Wallet.ID != wallet {
		t.Fatal("incorrect owner-scoped list", err)
	}
	t.Log("Wallet ledger account, posted allocation, draft exclusion, posted move-back, target progress, owner isolation verified; rolling back fixtures")
}
