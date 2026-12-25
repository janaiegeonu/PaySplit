package beneficiaries

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"time"
)

// All fixtures are synthetic, restricted to paysplit_test, and rolled back.
func TestBeneficiaryManagementPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal("test pool unavailable")
	}
	defer pool.Close()
	var db string
	if e = pool.QueryRow(ctx, "SELECT current_database()").Scan(&db); e != nil || db != "paysplit_test" {
		t.Fatal("requires paysplit_test database")
	}
	tx, e := pool.BeginTx(ctx, pgx.TxOptions{})
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	var owner string
	if e = tx.QueryRow(ctx, `INSERT INTO users(public_id,first_name,last_name,email,password_hash) VALUES($1,'Beneficiary','Test',$2,'test-placeholder') RETURNING id::text`, "BEN"+suffix[:29], suffix+"@example.invalid").Scan(&owner); e != nil {
		t.Fatal(e)
	}
	makeBeneficiary := func() string {
		t.Helper()
		var id string
		if e := tx.QueryRow(ctx, `INSERT INTO beneficiaries(user_id,name,category,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,lookup_provider,lookup_environment,account_resolved_at) VALUES($1::text::uuid,'Test recipient','family','QA TEST',$2,'0001','Zenith Bank','057','paystack','test',now()) RETURNING id::text`, owner, []byte("synthetic-test-ciphertext")).Scan(&id); e != nil {
			t.Fatal(e)
		}
		return id
	}
	id := makeBeneficiary()
	unused := makeBeneficiary()
	page, e := readBeneficiaryActivity(ctx, tx, owner, id, 20, 0)
	if e != nil || page.LinkedSplitRule != nil || len(page.Entries) != 0 {
		t.Fatalf("empty activity: %v", e)
	}
	if _, e = readBeneficiaryActivity(ctx, tx, uuid.NewString(), id, 20, 0); !errors.Is(e, ErrNotFound) {
		t.Fatal("cross-user read accepted")
	}
	ruleSQL := `INSERT INTO split_rules(user_id,name,destination_type,beneficiary_id,allocation_type,fixed_amount_kobo,priority) VALUES($1::text::uuid,'Test draft','beneficiary',$2::text::uuid,'fixed',100000,1)`
	if _, e = tx.Exec(ctx, ruleSQL, owner, id); e != nil {
		t.Fatal(e)
	}
	page, e = readBeneficiaryActivity(ctx, tx, owner, id, 20, 0)
	if e != nil || page.LinkedSplitRule == nil || page.LinkedSplitRule.Status != "draft" {
		t.Fatalf("linked rule: %v", e)
	}
	// Use savepoints for expected constraint errors to preserve outer fixtures.
	expectConstraint := func(name string, fn func(pgx.Tx) error) {
		t.Helper()
		sp, e := tx.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		e = fn(sp)
		_ = sp.Rollback(ctx)
		var pe *pgconn.PgError
		if !errors.As(e, &pe) || pe.Code != "23514" || pe.ConstraintName != name {
			t.Fatalf("expected %s, got %v", name, e)
		}
	}
	expectConstraint("beneficiary_archive_safe", func(sp pgx.Tx) error {
		_, e := sp.Exec(ctx, `UPDATE beneficiaries SET status='archived' WHERE id=$1::text::uuid`, id)
		return e
	})
	expectConstraint("beneficiary_identity_immutable", func(sp pgx.Tx) error {
		_, e := sp.Exec(ctx, `UPDATE beneficiaries SET bank_code='058' WHERE id=$1::text::uuid`, id)
		return e
	})

	// Pending allocation and transaction fixtures: neither represents a transfer.
	var executionID, transactionID string
	if e = tx.QueryRow(ctx, `INSERT INTO split_executions(user_id,execution_type,percentage_basis_kobo,eligible_amount_kobo) VALUES($1::text::uuid,'manual',100000,100000) RETURNING id::text`, owner).Scan(&executionID); e != nil {
		t.Fatal(e)
	}
	if e = tx.QueryRow(ctx, `INSERT INTO transactions(user_id,reference,transaction_type,status,amount_kobo,split_execution_id) VALUES($1::text::uuid,$2,'beneficiary_transfer','pending',100000,$3::text::uuid) RETURNING id::text`, owner, "BEN-"+suffix, executionID).Scan(&transactionID); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO split_allocations(split_execution_id,user_id,split_rule_id,transaction_id,rule_name_snapshot,destination_type_snapshot,destination_id_snapshot,destination_name_snapshot,allocation_type_snapshot,fixed_amount_kobo_snapshot,priority_snapshot,requested_amount_kobo,status) VALUES($1::text::uuid,$2::text::uuid,$3::text::uuid,$4::text::uuid,'Test draft','beneficiary',$5::text::uuid,'Test recipient','fixed',100000,1,100000,'pending')`, executionID, owner, page.LinkedSplitRule.ID, transactionID, id); e != nil {
		t.Fatal(e)
	}
	page, e = readBeneficiaryActivity(ctx, tx, owner, id, 1, 0)
	if e != nil || len(page.Entries) != 1 || page.Entries[0].TransactionStatus == nil || *page.Entries[0].TransactionStatus != "pending" || page.Entries[0].AllocatedKobo != 0 {
		t.Fatalf("pending activity: %v", e)
	}
	expectConstraint("beneficiary_archive_safe", func(sp pgx.Tx) error {
		_, e := sp.Exec(ctx, `UPDATE beneficiaries SET status='archived' WHERE id=$1::text::uuid`, unused)
		return e
	})
	if _, e = tx.Exec(ctx, `UPDATE transactions SET status='failed' WHERE id=$1::text::uuid`, transactionID); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `UPDATE split_rules SET status='deleted',deleted_at=now() WHERE beneficiary_id=$1::text::uuid`, id); e != nil {
		t.Fatal(e)
	}
	expectConstraint("beneficiary_archive_safe", func(sp pgx.Tx) error {
		_, e := sp.Exec(ctx, `UPDATE beneficiaries SET status='archived' WHERE id=$1::text::uuid`, id)
		return e
	})
	b, e := archiveBeneficiaryInTx(ctx, tx, owner, unused)
	if e != nil || b.Status != "archived" {
		t.Fatalf("archive: %v", e)
	}
	b2, e := archiveBeneficiaryInTx(ctx, tx, owner, unused)
	if e != nil || !b.UpdatedAt.Equal(b2.UpdatedAt) {
		t.Fatal("archive not idempotent")
	}
	expectConstraint("beneficiary_destination_active", func(sp pgx.Tx) error { _, e := sp.Exec(ctx, ruleSQL, owner, unused); return e })
	expectConstraint("beneficiary_archive_safe", func(sp pgx.Tx) error {
		_, e := sp.Exec(ctx, `UPDATE beneficiaries SET status='active' WHERE id=$1::text::uuid`, unused)
		return e
	})
	t.Log("Beneficiary ownership, linked rule, pending activity, historical protection, immutable identity, archive and archived destination guard verified; rolling back fixtures")
}
