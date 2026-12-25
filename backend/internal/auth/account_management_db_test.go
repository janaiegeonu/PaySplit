package auth

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAccountManagementPasswordCompatibility(t *testing.T) {
	password := "Synthetic-only-password-42!"
	h, e := HashPassword(password)
	if e != nil {
		t.Fatal("existing password hashing failed")
	}
	if !accountManagementPasswordOK(h, password) {
		t.Fatal("account management must use the existing auth password algorithm")
	}
	if accountManagementPasswordOK(h, "incorrect-synthetic-password") {
		t.Fatal("incorrect password accepted")
	}
}

// Verify the SQL eligibility policy and audit schema using rollback-only fixtures.
func TestAccountManagementPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var db string
	if e = pool.QueryRow(ctx, "SELECT current_database()").Scan(&db); e != nil || db != "paysplit_test" {
		t.Fatal("refusing to test outside paysplit_test")
	}
	tx, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e = tx.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	id := uuid.New()
	suffix := strings.ReplaceAll(id.String(), "-", "")
	exec(`INSERT INTO users(id,public_id,first_name,last_name,email,password_hash,email_verified_at) VALUES($1,$2,'Synthetic','Account',$3,'test-only',NOW())`, id, "PAY"+suffix[:29], suffix+"@example.invalid")
	var allowed bool
	check := func(want bool) {
		t.Helper()
		if e = tx.QueryRow(ctx, `SELECT (`+accountNameAllowedSQL+`) FROM users u WHERE u.id=$1`, id).Scan(&allowed); e != nil || allowed != want {
			t.Fatal("unexpected name correction policy", allowed, e)
		}
	}
	check(true)
	var before, after int64
	if e = tx.QueryRow(ctx, `SELECT kyc_identity_version FROM users WHERE id=$1`, id).Scan(&before); e != nil {
		t.Fatal(e)
	}
	exec(`UPDATE users SET first_name='Corrected',updated_at=NOW() WHERE id=$1`, id)
	if e = tx.QueryRow(ctx, `SELECT kyc_identity_version FROM users WHERE id=$1`, id).Scan(&after); e != nil || after != before+1 {
		t.Fatal("identity version not incremented", e)
	}
	exec(`INSERT INTO kyc_cases(user_id,country_code,identity_type,provider,provider_reference,status,liveness_status,reviewed_at) VALUES($1,'NG','bvn','bytid',$2,'approved','passed',NOW())`, id, uuid.NewString())
	check(false)
	exec(`INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'account_confirmation_failed','user',$1)`, id)
	var count int64
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_type='user' AND actor_id=$1 AND action='account_confirmation_failed' AND created_at>NOW()-interval '15 minutes'`, id).Scan(&count); e != nil || count != 1 {
		t.Fatal("audit budget query failed", e)
	}
	t.Log("Name correction policy, identity version and audit schema verified; rolling back fixtures")
}
