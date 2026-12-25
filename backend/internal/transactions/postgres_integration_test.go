package transactions

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Read real financial rows inside a rollback-only fixture transaction.
// No provider calls, no changes to real KYC, and no committed synthetic funds.
func TestTransactionHistoryPostgres(t *testing.T) {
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
	defer tx.Rollback(context.Background())
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	makeUser := func() uuid.UUID {
		t.Helper()
		u := uuid.New()
		s := strings.ReplaceAll(u.String(), "-", "")
		exec(`INSERT INTO users(id,public_id,first_name,last_name,email,password_hash,email_verified_at) VALUES($1,$2,'Synthetic','History',$3,'test-only',NOW())`, u, "HIS"+s[:29], s+"@example.invalid")
		return u
	}
	u, other := makeUser(), makeUser()
	salary, balance, wallet := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO salary_accounts(id,user_id,provider,environment,provider_account_id,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,currency_code,status,provisioned_at) VALUES($1,$2,'local_sandbox','test',$3,'Test only',decode('00','hex'),'0001','PaySplit Simulator','SIMULATOR','NGN','provisioned',NOW())`, salary, u, "local-salary-"+salary.String())
	exec(`INSERT INTO ledger_accounts(id,account_code,account_name,account_role,account_type,normal_side,user_id,salary_account_id) VALUES($1,$2,'Synthetic salary','salary_balance','liability','credit',$3,$4)`, balance, "hist-salary-"+salary.String(), u, salary)
	exec(`INSERT INTO wallets(id,user_id,name,category) VALUES($1,$2,'History wallet','savings')`, wallet, u)
	var walletLedger, cash uuid.UUID
	if e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE wallet_id=$1`, wallet).Scan(&walletLedger); e != nil {
		t.Fatal(e)
	}
	exec(`INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,provider,provider_environment) VALUES('hist-cash-'||gen_random_uuid()::text,'Synthetic cash','provider_cash','asset','debit','local_sandbox','sandbox') ON CONFLICT (provider,provider_environment,currency_code) WHERE account_role='provider_cash' DO NOTHING`)
	if e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE account_role='provider_cash' AND provider='local_sandbox' AND provider_environment='sandbox' AND currency_code='NGN'`).Scan(&cash); e != nil {
		t.Fatal(e)
	}
	post := func(tid, debit, credit uuid.UUID, kind string, amount int64, at time.Time) {
		t.Helper()
		j := uuid.New()
		exec(`INSERT INTO ledger_journals(id,user_id,transaction_id,journal_reference,journal_type) VALUES($1,$2,$3,$4,$5)`, j, u, tid, "hist-j-"+j.String(), kind)
		exec(`INSERT INTO ledger_entries(journal_id,ledger_account_id,entry_sequence,entry_side,amount_kobo) VALUES($1,$2,1,'debit',$4),($1,$3,2,'credit',$4)`, j, debit, credit, amount)
		exec(`UPDATE ledger_journals SET status='posted',posted_at=$2 WHERE id=$1`, j, at)
	}
	pay := func(amount int64, at time.Time) (uuid.UUID, uuid.UUID) {
		t.Helper()
		p, tid := uuid.New(), uuid.New()
		ref := "sim-" + p.String()
		exec(`INSERT INTO salary_payments(id,user_id,salary_account_id,provider,environment,provider_payment_reference,payment_origin,amount_kobo,status,received_at,confirmed_at) VALUES($1,$2,$3,'local_sandbox','sandbox',$4,'admin_sandbox',$5,'confirmed',$6,$6)`, p, u, salary, ref, amount, at)
		exec(`INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo,description,source_description,destination_description,salary_payment_id,provider,provider_environment,provider_reference,created_at,completed_at) VALUES($1,$2,$3,'admin_test_payin','succeeded',$4,'Synthetic salary receipt','Simulator','Salary balance',$5,'local_sandbox','sandbox',$6,$7,$7)`, tid, u, "hist-pay-"+tid.String(), amount, p, ref, at)
		post(tid, cash, balance, "salary_receipt", amount, at)
		return p, tid
	}
	from, _ := parseDate("2026-12-01")
	_, _ = pay(10000000, from.Add(-time.Hour))
	payment, receipt := pay(30000000, from.Add(time.Hour))
	rule, execution, allocation, tid := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	at := from.Add(2 * time.Hour)
	exec(`INSERT INTO split_rules(id,user_id,name,destination_type,wallet_id,allocation_type,fixed_amount_kobo,priority,status,activated_at) VALUES($1,$2,'History rule','wallet',$3,'fixed',3000000,1,'active',NOW())`, rule, u, wallet)
	exec(`INSERT INTO split_executions(id,user_id,execution_type,salary_payment_id,status,percentage_basis_kobo,eligible_amount_kobo,started_at,completed_at) VALUES($1,$2,'automatic',$3,'successful',30000000,30000000,$4,$4)`, execution, u, payment, at)
	exec(`INSERT INTO split_execution_funding(execution_id,user_id,salary_payment_id,funded_amount_kobo) VALUES($1,$2,$3,30000000)`, execution, u, payment)
	exec(`INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo,description,source_description,destination_description,split_execution_id,provider,provider_environment,created_at,completed_at) VALUES($1,$2,$3,'wallet_allocation','succeeded',3000000,'Synthetic wallet allocation','Salary balance','History wallet',$4,'local_sandbox','sandbox',$5,$5)`, tid, u, "hist-alloc-"+tid.String(), execution, at)
	post(tid, balance, walletLedger, "wallet_allocation", 3000000, at)
	exec(`INSERT INTO split_allocations(id,split_execution_id,user_id,split_rule_id,transaction_id,rule_name_snapshot,destination_type_snapshot,destination_id_snapshot,destination_name_snapshot,allocation_type_snapshot,fixed_amount_kobo_snapshot,priority_snapshot,requested_amount_kobo,allocated_amount_kobo,status,execution_order,available_before_kobo) VALUES($1,$2,$3,$4,$5,'History rule','wallet',$6,'History wallet','fixed',3000000,1,3000000,3000000,'successful',1,30000000)`, allocation, execution, u, rule, tid, wallet)
	pending := uuid.New()
	exec(`INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo,created_at) VALUES($1,$2,$3,'wallet_to_salary','pending',100,$4)`, pending, u, "hist-pending-"+pending.String(), at)
	// Force deferred ledger constraints to run even though the fixture rolls back.
	exec(`SET CONSTRAINTS ALL IMMEDIATE`)
	f, _ := parseFilter(url.Values{"from": {"2026-12-01"}, "to": {"2026-12-01"}}, false)
	rows, e := listRecords(ctx, tx, u.String(), f)
	if e != nil || len(rows) != 3 {
		t.Fatal("history count", len(rows), e)
	}
	f.Wallet = wallet.String()
	rows, e = listRecords(ctx, tx, u.String(), f)
	if e != nil || len(rows) != 1 || rows[0].ID != tid.String() || str(rows[0].RuleName) != "History rule" {
		t.Fatal("wallet history", rows, e)
	}
	f.Wallet = ""
	f.Search = "SYNTHETIC SALARY"
	rows, e = listRecords(ctx, tx, u.String(), f)
	if e != nil || len(rows) != 1 || rows[0].ID != receipt.String() {
		t.Fatal("search", rows, e)
	}
	r, e := getRecord(ctx, tx, u.String(), receipt.String())
	if e != nil || r.prepare() != nil || !r.ReceiptAvailable {
		t.Fatal("receipt", e)
	}
	r, e = getRecord(ctx, tx, u.String(), pending.String())
	if e != nil || r.prepare() != nil || r.ReceiptAvailable {
		t.Fatal("pending receipt", e)
	}
	if _, e = getRecord(ctx, tx, other.String(), receipt.String()); !errors.Is(e, ErrNotFound) {
		t.Fatal("ownership", e)
	}
	f, _ = parseFilter(url.Values{"from": {"2026-12-01"}, "to": {"2026-12-01"}}, true)
	s, e := readStatement(ctx, tx, u.String(), f)
	if e != nil || s.Opening != "10000000" || len(s.Rows) != 2 || s.Rows[0].Credit != 30000000 || s.Rows[1].Debit != 3000000 || s.Rows[1].Credit != 3000000 {
		t.Fatal("statement", s, e)
	}
	var b bytes.Buffer
	if e = writeStatement(&b, s, f); e != nil || !strings.Contains(b.String(), "Closing balance kobo,40000000") {
		t.Fatal("closing balance", b.String(), e)
	}
	s, e = readStatement(ctx, tx, other.String(), f)
	if e != nil || s.Opening != "0" || len(s.Rows) != 0 {
		t.Fatal("foreign statement", s, e)
	}
	t.Log("Owner scope, filters, posted receipt, pending exclusion, opening/closing balance and internal wallet reconciliation verified; rolling back fixtures")
}
