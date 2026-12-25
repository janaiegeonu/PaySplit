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

// Local, rollback-only financial fixture. No Flutterwave API requests.
func TestFlutterwavePayoutPostingPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil || cfg.ConnConfig.Database != "paysplit_test" || !AllowedDatabase(cfg.ConnConfig.Host, cfg.ConnConfig.Database) {
		t.Fatal("local test database required")
	}
	for _, f := range cfg.ConnConfig.Fallbacks {
		if !AllowedDatabase(f.Host, cfg.ConnConfig.Database) {
			t.Fatal("local fallback required")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var db string
	if e = pool.QueryRow(ctx, "SELECT current_database()").Scan(&db); e != nil || db != "paysplit_test" {
		t.Fatal("test database required", e)
	}
	for _, success := range []bool{true, false} {
		t.Run(fmt.Sprint(success), func(t *testing.T) {
			tx, e := pool.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer rollback(tx)
			exec := func(sql string, args ...any) {
				t.Helper()
				if _, e := tx.Exec(ctx, sql, args...); e != nil {
					t.Fatal(e)
				}
			}
			u, s, evt, b := uuid.New(), uuid.New(), uuid.New(), uuid.New()
			charge := time.Now().UnixNano() / 1000
			net := int64(98000)
			exec(`INSERT INTO users(id,public_id,first_name,last_name,email,password_hash,email_verified_at) VALUES($1,$2,'Fixture','Payout',$3,'test-only',NOW())`, u, "PAY"+u.String()[:8], u.String()+"@example.invalid")
			exec(`INSERT INTO salary_accounts(id,user_id,provider,environment,provider_account_id,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,currency_code,status,provisioned_at) VALUES($1,$2,'flutterwave','test',$3,'Fixture',decode('00','hex'),'1234','Mock Bank','090567','NGN','provisioned',NOW())`, s, u, "fixture-"+s.String())
			exec(`INSERT INTO provider_events(id,provider,environment,external_event_id,event_type,payload_hash,signature_verified) VALUES($1,'flutterwave','sandbox',$2,'charge.completed',repeat('a',64),true)`, evt, fmt.Sprint(charge))
			exec(`INSERT INTO beneficiaries(id,user_id,name,category,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,lookup_provider,lookup_environment,account_resolved_at) VALUES($1,$2,'Fixture recipient','family','Test only',decode('01','hex'),'0032','Access Bank','044','flutterwave','test',NOW())`, b, u)
			exec(`INSERT INTO split_rules(user_id,name,destination_type,beneficiary_id,allocation_type,fixed_amount_kobo,priority,status,activated_at) VALUES($1,'Payout','beneficiary',$2,'fixed',10000,1,'active',NOW())`, u, b)
			ev := flutterwavesandbox.Evidence{ID: charge, AmountKobo: 100000, FeeKobo: 2000, SettledKobo: &net, Status: "successful", Currency: "NGN", Environment: "test", ExpectedMatched: true}
			payment, balance, e := postFlutterwaveReceipt(ctx, tx, u, s, evt, ev)
			if e != nil {
				t.Fatal(e)
			}
			rules, e := loadSplitRules(ctx, tx, u)
			if e != nil || len(rules) != 1 {
				t.Fatal(e)
			}
			rules[0].PayoutBank = "044"
			rules[0].PayoutCap = 5000
			rules[0].PayoutCipher = []byte{1}
			plan, e := planSplitAvailable(100000, net, rules)
			if e != nil {
				t.Fatal(e)
			}
			v, e := persistSplitProvider(ctx, tx, u, payment, balance, 100000, net, rules, plan, "automatic", "fixture", "", "flutterwave")
			if e != nil || v.Status != "processing" || v.Remaining != 83000 || v.ReservedTotal != 15000 {
				t.Fatal(v, e)
			}
			p, e := scanPayout(tx.QueryRow(ctx, payoutSelect+` WHERE p.user_id=$1`, u))
			if e != nil {
				t.Fatal(e)
			}
			pid := charge + 1
			exec(`UPDATE flutterwave_payouts SET state='submitted',provider_id=$2 WHERE id=$1`, p.ID, pid)
			exec(`INSERT INTO transfer_attempts(transaction_id,provider,environment,attempt_number,provider_idempotency_key,provider_reference,status) VALUES($1,'flutterwave','sandbox',1,$2,$3,'pending')`, p.Transaction, p.Ref, fmt.Sprint(pid))
			state := "FAILED"
			fee := int64(0)
			want := net
			if success {
				state = "SUCCESSFUL"
				fee = 1075
				want = net - 10000 - fee
			}
			proof := flutterwavesandbox.Evidence{Kind: "transfer", ID: pid, Reference: p.Ref, Status: state, Currency: "NGN", AmountKobo: 10000, FeeKobo: fee, ExpectedMatched: true, Environment: "test"}
			bad := proof
			bad.FeeKobo = 5001
			if e = finishPayoutTx(ctx, tx, p, bad); e == nil {
				t.Fatal("over-cap fee accepted")
			}
			if e = finishPayoutTx(ctx, tx, p, proof); e != nil {
				t.Fatal(e)
			}
			if e = finishPayoutTx(ctx, tx, p, proof); e != nil {
				t.Fatal("replay", e)
			}
			v, e = readSplit(ctx, tx, u, p.Execution)
			if e != nil || v.Remaining != want || v.ReservedTotal != 0 {
				t.Fatal(v, e)
			}
			if success && (v.Status != "successful" || v.BeneficiaryTotal != 10000 || v.PayoutFees != fee) || !success && (v.Status != "failed" || v.BeneficiaryTotal != 0) {
				t.Fatal(v)
			}
			exec(`SET CONSTRAINTS ALL IMMEDIATE`)
			var bal, hold int64
			if e = tx.QueryRow(ctx, `SELECT COALESCE(SUM(CASE WHEN entry_side='credit' THEN amount_kobo ELSE -amount_kobo END),0)::bigint FROM ledger_entries WHERE ledger_account_id=$1`, p.Salary).Scan(&bal); e != nil || bal != want {
				t.Fatal(bal, e)
			}
			if e = tx.QueryRow(ctx, `SELECT COALESCE(SUM(CASE WHEN entry_side='credit' THEN amount_kobo ELSE -amount_kobo END),0)::bigint FROM ledger_entries WHERE ledger_account_id=$1`, p.Payable).Scan(&hold); e != nil || hold != 0 {
				t.Fatal(hold, e)
			}
		})
	}
}
