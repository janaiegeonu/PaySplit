package txmail

import (
	"context"
	"github.com/jackc/pgx/v5"
	"os"
	"testing"
	"time"
)

// Query-level integration test: temp tables shadow the production names on this
// dedicated connection. No actual user, KYC, ledger or delivery rows are changed.
func TestHostedLifecycleProjectionPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("export TEST_DATABASE_URL for local integration test")
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil || cfg.Database != "paysplit_test" || !hostedTestLocalHost(cfg.Host) {
		t.Fatal("local paysplit_test required")
	}
	for _, f := range cfg.Fallbacks {
		if !hostedTestLocalHost(f.Host) {
			t.Fatal("nonlocal fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("test connection failed")
	}
	defer c.Close(context.Background())
	var db string
	if err = c.QueryRow(ctx, "SELECT current_database()").Scan(&db); err != nil || db != "paysplit_test" {
		t.Fatal("wrong database")
	}
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`CREATE TEMP TABLE users(id uuid,email text,account_status text,email_verified_at timestamptz);
 CREATE TEMP TABLE email_notification_preferences(user_id uuid PRIMARY KEY,salary_received boolean,wallet_receipts boolean,allocation_alerts boolean,monthly_summary boolean);
 CREATE TEMP TABLE local_notification_events(user_id uuid,event_id text,kind text,financial_status text,amount_kobo bigint,occurred_at timestamptz,split_execution_id uuid);
 CREATE TEMP TABLE split_allocations(id uuid,user_id uuid,split_execution_id uuid,transaction_id uuid,status text,destination_type_snapshot text,allocated_amount_kobo bigint);
 CREATE TEMP TABLE transactions(id uuid,user_id uuid,split_execution_id uuid,status text,amount_kobo bigint,reference text,transaction_type text,currency_code text,provider text,provider_environment text,completed_at timestamptz);
 CREATE TEMP TABLE ledger_journals(transaction_id uuid,user_id uuid,posted_at timestamptz,status text,journal_type text,currency_code text);
 CREATE TEMP TABLE kyc_cases(user_id uuid,current_attempt_id uuid,provider text,status text,reviewed_at timestamptz,updated_at timestamptz);
 CREATE TEMP TABLE kyc_attempts(id uuid,user_id uuid,provider text,environment text);
 CREATE TEMP TABLE transactional_email_deliveries(user_id uuid,event_key text,kind text,state text,PRIMARY KEY(user_id,event_key));`)
	const u = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	const other = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	const x = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	const a = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	const tr = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	const k = "ffffffff-ffff-ffff-ffff-ffffffffffff"
	const email = "tester@example.com"
	var from time.Time
	if err = tx.QueryRow(ctx, `SELECT (date_trunc('month',now() AT TIME ZONE 'Africa/Lagos')-interval '1 month') AT TIME ZONE 'Africa/Lagos'`).Scan(&from); err != nil {
		t.Fatal(err)
	}
	at := from.Add(time.Hour)
	now := time.Now().Add(-time.Minute)
	exec(`INSERT INTO users VALUES($1,$2,'active',$3),($4,'other@example.com','active',$3)`, u, email, at, other)
	exec(`INSERT INTO email_notification_preferences VALUES($1,true,true,true,true)`, u)
	exec(`INSERT INTO local_notification_events VALUES($1,'salary:'||$1::uuid::text,'salary_received','confirmed',30000000,$3,NULL),($1,'split:'||$2::uuid::text,'split_completed','partially_completed',NULL,$3,$2),($1,'allocation:'||$2::uuid::text,'allocation_alert','skipped_insufficient_funds',1000000,$3,$2),($4,'salary:'||$4::uuid::text,'salary_received','confirmed',99999999,$3,NULL)`, u, x, at, other)
	exec(`INSERT INTO split_allocations VALUES($1,$2,$3,$4,'successful','wallet',10000000)`, a, u, x, tr)
	exec(`INSERT INTO transactions VALUES($1,$2,$3,'succeeded',10000000,'flw-alloc-'||$4::uuid::text,'wallet_allocation','NGN','flutterwave','sandbox',$5)`, tr, u, x, a, at)
	exec(`INSERT INTO ledger_journals VALUES($1,$2,$3,'posted','wallet_allocation','NGN')`, tr, u, at)
	exec(`INSERT INTO kyc_cases VALUES($1,$2,'bytid','approved',$3,$3)`, u, k, now)
	exec(`INSERT INTO kyc_attempts VALUES($1,$2,'bytid','test')`, k, u)
	read := func(monthly bool) map[string]Event {
		t.Helper()
		rows, e := tx.Query(ctx, hostedCandidates, email, from, 50, monthly)
		if e != nil {
			t.Fatal(e)
		}
		defer rows.Close()
		m := map[string]Event{}
		for rows.Next() {
			var who string
			var v Event
			if e = rows.Scan(&who, &v.Key, &v.Kind, &v.Status, &v.Amount, &v.OccurredAt, &v.Reference, &v.SalaryTotal, &v.ExecutionCount, &v.AlertCount); e != nil {
				t.Fatal(e)
			}
			if who != u {
				t.Fatal("foreign event")
			}
			if _, e = ContentFor(v); e != nil {
				t.Fatal(e)
			}
			m[v.Kind] = v
		}
		if e = rows.Err(); e != nil {
			t.Fatal(e)
		}
		return m
	}
	if m := read(false); len(m) != 5 {
		t.Fatalf("want five events without monthly opt-in, got %d", len(m))
	}
	m := read(true)
	if len(m) != 6 {
		t.Fatalf("want six events, got %d", len(m))
	}
	v := m["monthly_summary"]
	if v.Amount != 10000000 || v.SalaryTotal != 30000000 || v.ExecutionCount != 1 || v.AlertCount != 1 {
		t.Fatal("monthly summary mismatch", v)
	}
	take := func(v Event) int64 {
		t.Helper()
		tag, e := tx.Exec(ctx, hostedClaim, email, from, 50, true, u, v.Key, v.Kind, v.Status, v.Amount, v.OccurredAt, v.Reference, v.SalaryTotal, v.ExecutionCount, v.AlertCount)
		if e != nil {
			t.Fatal(e)
		}
		return tag.RowsAffected()
	}
	changed := v
	changed.Amount++
	if take(changed) != 0 {
		t.Fatal("changed evidence accepted")
	}
	if take(v) != 1 || take(v) != 0 {
		t.Fatal("claim not unique")
	}
	if _, ok := read(true)["monthly_summary"]; ok {
		t.Fatal("claimed monthly summary reappeared")
	}
	exec(`UPDATE kyc_cases SET status='action_required' WHERE user_id=$1`, u)
	if take(m["verification_result"]) != 0 {
		t.Fatal("stale KYC approval accepted")
	}
	if read(true)["verification_result"].Status != "action_required" {
		t.Fatal("new decision missing")
	}
	exec(`UPDATE email_notification_preferences SET salary_received=false,wallet_receipts=false,allocation_alerts=false,monthly_summary=false WHERE user_id=$1`, u)
	disabled := read(true)
	for _, kind := range []string{"salary_received", "wallet_receipt", "allocation_alert", "monthly_summary"} {
		if _, ok := disabled[kind]; ok {
			t.Fatal("disabled optional email appeared", kind)
		}
	}
	if _, ok := disabled["welcome"]; !ok {
		t.Fatal("mandatory welcome suppressed")
	}
	if _, ok := disabled["verification_result"]; !ok {
		t.Fatal("mandatory verification suppressed")
	}
	if take(m["salary_received"]) != 0 {
		t.Fatal("disabled email claim accepted")
	}
	t.Log("owner scope, monthly opt-in and totals, unique claim, stale evidence rejected; temporary fixtures rolled back")
}

func hostedTestLocalHost(h string) bool {
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "/var/run/postgresql" || h == "/run/postgresql"
}
