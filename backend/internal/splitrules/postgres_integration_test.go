package splitrules

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Runs the actual store against the migrated, isolated test database. The
// store's nested transactions are savepoints of the outer test transaction.
// No financial authorization is fabricated and no ledger entries are posted.
func TestSplitRulesPostgres(t *testing.T) {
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
	s := postgresStore{tx}
	user := func() string {
		t.Helper()
		suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
		var id string
		if e := tx.QueryRow(ctx, `INSERT INTO users(public_id,first_name,last_name,email,password_hash,email_verified_at) VALUES($1,'Rule','Test',$2,'test-placeholder',NOW()) RETURNING id::text`, "RUL"+suffix[:29], suffix+"@example.invalid").Scan(&id); e != nil {
			t.Fatal(e)
		}
		return id
	}
	wallet := func(u, name string) string {
		t.Helper()
		var id string
		if e := tx.QueryRow(ctx, `INSERT INTO wallets(user_id,name,category) VALUES($1::text::uuid,$2,'savings') RETURNING id::text`, u, name).Scan(&id); e != nil {
			t.Fatal(e)
		}
		return id
	}
	u, otherUser := user(), user()
	w1, w2, w3, wOther := wallet(u, "First"), wallet(u, "Second"), wallet(u, "Archived"), wallet(otherUser, "Other")
	if _, e = tx.Exec(ctx, `UPDATE wallets SET status='archived' WHERE id=$1::text::uuid`, w3); e != nil {
		t.Fatal(e)
	}
	var b string
	if e = tx.QueryRow(ctx, `INSERT INTO beneficiaries(user_id,name,category,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code) VALUES($1::text::uuid,'Synthetic recipient','family','Fixture',decode('00','hex'),'0001','Fixture bank','057') RETURNING id::text`, u).Scan(&b); e != nil {
		t.Fatal(e)
	}
	amount := int64(2500000)
	points := 1000
	makeInput := func(id string) Input {
		return Input{Name: "Savings", DestinationType: "wallet", DestinationID: id, AllocationType: "percentage", PercentageBasisPoints: &points, Priority: 1}
	}
	create := func(in Input) Rule {
		t.Helper()
		v, e := s.Create(ctx, u, in)
		if e != nil {
			t.Fatal(e)
		}
		if v.Status != "draft" || v.ExecutionEnabled {
			t.Fatal("not a safe draft")
		}
		return v
	}
	first := create(makeInput(w1))
	second := create(makeInput(w2))
	third := create(Input{Name: "Support", DestinationType: "beneficiary", DestinationID: b, AllocationType: "fixed", FixedAmountKobo: &amount, Priority: 2})
	if first.DestinationName != "First" || third.DestinationName != "Synthetic recipient" {
		t.Fatal("destination metadata mismatch")
	}
	for _, id := range []string{w1, w3, wOther} {
		if _, e = s.Create(ctx, u, makeInput(id)); !errors.Is(e, ErrConflict) {
			t.Fatalf("unsafe destination accepted: %v", e)
		}
	}
	if _, e = s.Get(ctx, otherUser, first.ID); !errors.Is(e, ErrNotFound) {
		t.Fatal("cross-owner read was not rejected", e)
	}
	if _, e = s.History(ctx, otherUser, first.ID, 20, 0); !errors.Is(e, ErrNotFound) {
		t.Fatal("cross-owner history was not rejected", e)
	}
	all, e := s.List(ctx, u, "all", 100, 0)
	if e != nil || len(all) != 3 || all[0].ID != first.ID || all[1].ID != second.ID || all[2].ID != third.ID {
		t.Fatal("priority/tie ordering failed", e)
	}
	if _, e = s.Change(ctx, u, first.ID, Change{Action: "activate", ExpectedUpdatedAt: first.UpdatedAt}); !errors.Is(e, ErrEligibility) {
		t.Fatal("unverified activation not rejected", e)
	}
	edit := first.Input
	edit.Priority = 3
	edit.Name = "Updated savings"
	updated, e := s.Change(ctx, u, first.ID, Change{Action: "edit", Input: edit, ExpectedUpdatedAt: first.UpdatedAt})
	if e != nil || updated.Priority != 3 || updated.Name != edit.Name || updated.Status != "draft" {
		t.Fatal("edit failed", e)
	}
	if _, e = s.Change(ctx, u, first.ID, Change{Action: "edit", Input: edit, ExpectedUpdatedAt: first.UpdatedAt}); !errors.Is(e, ErrConflict) {
		t.Fatal("stale edit not rejected", e)
	}
	edit.DestinationID = w2
	if _, e = s.Change(ctx, u, first.ID, Change{Action: "edit", Input: edit, ExpectedUpdatedAt: updated.UpdatedAt}); !errors.Is(e, ErrConflict) {
		t.Fatal("destination change not rejected", e)
	}
	// A pending allocation protects a rule from modification/deletion. The
	// synthetic allocation has no ledger journal and never moves funds.
	var execution string
	if e = tx.QueryRow(ctx, `INSERT INTO split_executions(user_id,execution_type,percentage_basis_kobo,eligible_amount_kobo) VALUES($1::text::uuid,'manual',10000000,10000000) RETURNING id::text`, u).Scan(&execution); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO split_allocations(split_execution_id,user_id,split_rule_id,rule_name_snapshot,destination_type_snapshot,destination_id_snapshot,destination_name_snapshot,allocation_type_snapshot,fixed_amount_kobo_snapshot,priority_snapshot,requested_amount_kobo,status) VALUES($1::text::uuid,$2::text::uuid,$3::text::uuid,'Support','beneficiary',$4::text::uuid,'Synthetic recipient','fixed',2500000,2,2500000,'pending')`, execution, u, third.ID, b); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Change(ctx, u, third.ID, Change{Action: "delete", ExpectedUpdatedAt: third.UpdatedAt}); !errors.Is(e, ErrPending) {
		t.Fatal("pending allocation not protected", e)
	}
	hist, e := s.History(ctx, u, third.ID, 20, 0)
	if e != nil || len(hist) != 1 || hist[0].Status != "pending" || hist[0].RequestedAmountKobo != 2500000 || hist[0].AllocatedAmountKobo != 0 || hist[0].TransactionStatus != nil {
		t.Fatal("historical snapshot mismatch", e)
	}
	deleted, e := s.Change(ctx, u, first.ID, Change{Action: "delete", ExpectedUpdatedAt: updated.UpdatedAt})
	if e != nil || deleted.Status != "deleted" || deleted.DeletedAt == nil {
		t.Fatal("soft delete failed", e)
	}
	replacement := create(makeInput(w1))
	if replacement.ID == first.ID {
		t.Fatal("replacement reused deleted rule")
	}
	old, e := s.Get(ctx, u, first.ID)
	if e != nil || old.Status != "deleted" {
		t.Fatal("deleted record lost", e)
	}
	drafts, e := s.List(ctx, u, "draft", 100, 0)
	if e != nil || len(drafts) != 3 {
		t.Fatal("draft filter failed", e)
	}
	t.Log("Draft creation, ownership, archived/duplicate destinations, priority tie-break, KYC denial, stale review, pending history protection and soft deletion verified; rolling back fixtures")
}
