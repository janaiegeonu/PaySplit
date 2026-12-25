package wallets

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"testing"
	"time"
)

func TestWalletActivityArchivePostgres(t *testing.T) {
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
	var db string
	if err = pool.QueryRow(ctx, `SELECT current_database()`).Scan(&db); err != nil || db != "paysplit_test" {
		t.Fatal("refusing to run outside paysplit_test")
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	id := func(q string, args ...any) string {
		t.Helper()
		var v string
		if err := tx.QueryRow(ctx, q, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	newUser := func() string {
		return id(`INSERT INTO users(public_id,first_name,last_name,email,password_hash) VALUES(replace(gen_random_uuid()::text,'-',''),'Archive','Fixture',gen_random_uuid()::text||'@example.invalid','test-placeholder') RETURNING id::text`)
	}
	owner, other := newUser(), newUser()
	newWallet := func() string {
		return id(`INSERT INTO wallets(user_id,name,category) VALUES($1::text::uuid,'Fixture','savings') RETURNING id::text`, owner)
	}
	empty, linked, history := newWallet(), newWallet(), newWallet()
	page, err := readActivity(ctx, tx, owner, empty, 20, 0)
	if err != nil || len(page.Entries) != 0 || page.LinkedSplitRule != nil {
		t.Fatal("expected empty activity", err)
	}
	if _, err = readActivity(ctx, tx, other, empty, 20, 0); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign access", err)
	}
	ruleSQL := `INSERT INTO split_rules(user_id,name,destination_type,wallet_id,allocation_type,fixed_amount_kobo,priority) VALUES($1::text::uuid,'Fixture rule','wallet',$2::text::uuid,'fixed',100,1)`
	exec(ruleSQL, owner, linked)
	page, err = readActivity(ctx, tx, owner, linked, 20, 0)
	if err != nil || page.LinkedSplitRule == nil || page.LinkedSplitRule.Status != "draft" {
		t.Fatal("expected linked rule", err)
	}
	expectBlocked := func(wallet string) {
		t.Helper()
		sub, e := tx.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		defer sub.Rollback(context.Background())
		_, e = archiveInTx(ctx, sub, owner, wallet)
		if !errors.Is(e, ErrArchiveBlocked) {
			t.Fatal("expected archive blocked", e)
		}
	}
	expectBlocked(linked)
	// A draft entry is sufficient to block archiving. No money is posted.
	account := id(`SELECT id::text FROM ledger_accounts WHERE wallet_id=$1::text::uuid AND account_role='wallet_balance'`, history)
	txn := id(`INSERT INTO transactions(user_id,reference,transaction_type,status,amount_kobo) VALUES($1::text::uuid,gen_random_uuid()::text,'wallet_to_salary','pending',100) RETURNING id::text`, owner)
	expectBlocked(empty) // unresolved wallet-related transaction has no wallet FK
	journal := id(`INSERT INTO ledger_journals(user_id,transaction_id,journal_reference,journal_type) VALUES($1::text::uuid,$2::text::uuid,gen_random_uuid()::text,'wallet_to_salary') RETURNING id::text`, owner, txn)
	exec(`INSERT INTO ledger_entries(journal_id,ledger_account_id,entry_sequence,entry_side,amount_kobo) VALUES($1::text::uuid,$2::text::uuid,1,'debit',100)`, journal, account)
	page, err = readActivity(ctx, tx, owner, history, 1, 0)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].JournalStatus != "draft" || page.Entries[0].DebitKobo != 100 {
		t.Fatal("draft activity not returned", err)
	}
	exec(`UPDATE transactions SET status='failed' WHERE id=$1::text::uuid`, txn)
	expectBlocked(history) // history stays protected even after failure
	w, err := archiveInTx(ctx, tx, owner, empty)
	if err != nil || w.Status != "archived" {
		t.Fatal("unused wallet archive failed", err)
	}
	w, err = archiveInTx(ctx, tx, owner, empty)
	if err != nil || w.Status != "archived" {
		t.Fatal("archive repeat failed", err)
	}
	sub, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sub.Exec(ctx, ruleSQL, owner, empty)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.ConstraintName != "wallet_destination_active" {
		t.Fatal("archived destination accepted", err)
	}
	if err = sub.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log("Wallet activity, linked rule, draft protection, unresolved protection, archive and destination guard verified; rolling back fixtures")
}
