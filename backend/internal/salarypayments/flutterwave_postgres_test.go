package salarypayments

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
	"os"
	"testing"
	"time"
)

func TestFlutterwaveNetPostingPostgres(t *testing.T) {
	for _, incoming := range []bool{false, true} {
		name := "admin"
		if incoming {
			name = "provider"
		}
		t.Run(name, func(t *testing.T) { testFlutterwaveNetPosting(t, incoming) })
	}
}
func testFlutterwaveNetPosting(t *testing.T, incoming bool) {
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
		t.Fatal("test DB required", e)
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
	u, s, evt, w := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	chargeID := time.Now().UnixNano() / 1000
	exec(`INSERT INTO users(id,public_id,first_name,last_name,email,password_hash,email_verified_at) VALUES($1,$2,'Fixture','Flutterwave',$3,'test-only',NOW())`, u, "PAY"+u.String()[:8], u.String()+"@example.invalid")
	if posted, status, err := readPostedSalaryBalance(ctx, tx, u); err != nil || posted != nil || status != "not_integrated" {
		t.Fatal("unprovisioned balance must be unknown", posted, status, err)
	}
	exec(`INSERT INTO salary_accounts(id,user_id,provider,environment,provider_account_id,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,currency_code,status,provisioned_at) VALUES($1,$2,'flutterwave','test',$3,'Fixture only',decode('00','hex'),'1234','Mock Bank','090567','NGN','provisioned',NOW())`, s, u, "fixture-"+s.String())
	if posted, status, err := readPostedSalaryBalance(ctx, tx, u); err != nil || posted == nil || *posted != 0 || status != "empty_account" {
		t.Fatal("fresh provisioned account must show zero", posted, status, err)
	}
	exec(`INSERT INTO provider_events(id,provider,environment,external_event_id,event_type,payload_hash,signature_verified) VALUES($1,'flutterwave','sandbox',$2,'charge.completed',repeat('a',64),true)`, evt, fmt.Sprint(chargeID))
	exec(`INSERT INTO wallets(id,user_id,name,category) VALUES($1,$2,'Fixture wallet','savings')`, w, u)
	exec(`INSERT INTO split_rules(user_id,name,destination_type,wallet_id,allocation_type,percentage_basis_points,priority,status,activated_at) VALUES($1,'Ten percent','wallet',$2,'percentage',1000,1,'active',NOW())`, u, w)
	net := int64(29580000)
	ev := flutterwavesandbox.Evidence{ID: chargeID, AmountKobo: 30000000, FeeKobo: 420000, SettledKobo: &net, Status: "successful", Currency: "NGN", Environment: "test", ExpectedMatched: true}
	payment, balance, e := postFlutterwaveReceiptOrigin(ctx, tx, u, s, evt, ev, incoming)
	if e != nil {
		t.Fatal(e)
	}
	rules, e := loadSplitRules(ctx, tx, u)
	if e != nil {
		t.Fatal(e)
	}
	plan, e := planSplitAvailable(ev.AmountKobo, net, rules)
	if e != nil {
		t.Fatal(e)
	}
	result, e := persistSplitProvider(ctx, tx, u, payment, balance, ev.AmountKobo, net, rules, plan, "automatic", "fixture", "", "flutterwave")
	if e != nil {
		t.Fatal(e)
	}
	if result.WalletTotal != 3000000 || result.Remaining != 26580000 || result.PercentageBasis != 30000000 {
		t.Fatal(result)
	}
	exec(`SET CONSTRAINTS ALL IMMEDIATE`)
	var b int64
	if e = tx.QueryRow(ctx, `SELECT COALESCE(sum(CASE WHEN entry_side='credit' THEN amount_kobo ELSE -amount_kobo END),0)::bigint FROM ledger_entries WHERE ledger_account_id=$1`, balance).Scan(&b); e != nil || b != 26580000 {
		t.Fatal(b, e)
	}
	if posted, status, err := readPostedSalaryBalance(ctx, tx, u); err != nil || posted == nil || *posted != b || status != "posted_only" {
		t.Fatal("posted ledger balance must be preserved", posted, status, err)
	}
	var origin, kind string
	if e = tx.QueryRow(ctx, `SELECT p.payment_origin,t.transaction_type FROM salary_payments p JOIN transactions t ON t.salary_payment_id=p.id WHERE p.id=$1`, payment).Scan(&origin, &kind); e != nil {
		t.Fatal(e)
	}
	if incoming && (origin != "provider" || kind != "salary_credit") || !incoming && (origin != "admin_sandbox" || kind != "admin_test_payin") {
		t.Fatal(origin, kind)
	}
	var events int
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM local_notification_events WHERE salary_payment_id=$1 AND kind='salary_received'`, payment).Scan(&events); e != nil || events != 1 {
		t.Fatal(events, e)
	}
	// Unique receipt/event constraint prevents a second credit; use savepoint to preserve fixture.
	sp, e := tx.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer sp.Rollback(ctx)
	if _, _, e = postFlutterwaveReceiptOrigin(ctx, sp, u, s, evt, ev, incoming); e == nil {
		t.Fatal("duplicate receipt allowed")
	}
}
