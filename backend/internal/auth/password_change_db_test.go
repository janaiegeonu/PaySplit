package auth

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPasswordChangePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var db string
	if e = pool.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil || db != "paysplit_test" {
		t.Fatal("refusing non-test database")
	}
	tx, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer passwordChangeRollback(tx)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	old := "Old-Synthetic-Password42!"
	next := "New-Synthetic-Password43!"
	hash, e := HashPassword(old)
	if e != nil {
		t.Fatal(e)
	}
	id := uuid.New()
	suffix := strings.ReplaceAll(id.String(), "-", "")
	exec(`INSERT INTO users(id,public_id,first_name,last_name,email,password_hash,email_verified_at) VALUES($1,$2,'Synthetic','Password',$3,$4,NOW())`, id, "PAY"+suffix[:29], suffix+"@example.invalid", hash)
	_, token, e := generateSessionToken()
	if e != nil {
		t.Fatal(e)
	}
	_, other, e := generateSessionToken()
	if e != nil {
		t.Fatal(e)
	}
	for _, h := range []string{token, other} {
		exec(`INSERT INTO user_sessions(user_id,token_hash,expires_at) VALUES($1,$2,NOW()+interval '1 day')`, id, h)
	}
	v := passwordChangeInput{CurrentPassword: "incorrect", NewPassword: next, ConfirmPassword: next, Confirm: true}
	if e = changePasswordInTx(ctx, tx, id, token, v); !errors.Is(e, errPasswordChangeWrong) {
		t.Fatal("wrong password not rejected", e)
	}
	v.CurrentPassword = old
	if e = changePasswordInTx(ctx, tx, id, "not-a-session", v); !errors.Is(e, errPasswordChangeSession) {
		t.Fatal("foreign session accepted", e)
	}
	if e = changePasswordInTx(ctx, tx, id, token, v); e != nil {
		t.Fatal(e)
	}
	var got string
	var version int64
	if e = tx.QueryRow(ctx, `SELECT password_hash,kyc_identity_version FROM users WHERE id=$1`, id).Scan(&got, &version); e != nil || !accountManagementPasswordOK(got, next) || accountManagementPasswordOK(got, old) || version != 1 {
		t.Fatal("hash or identity version incorrect", e)
	}
	var live int
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM user_sessions WHERE user_id=$1 AND revoked_at IS NULL`, id).Scan(&live); e != nil || live != 0 {
		t.Fatal("sessions not revoked", e)
	}
	var audits int
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_id=$1 AND action='account_password_changed'`, id).Scan(&audits); e != nil || audits != 1 {
		t.Fatal("audit missing", e)
	}
	if e = changePasswordInTx(ctx, tx, id, token, v); !errors.Is(e, errPasswordChangeSession) {
		t.Fatal("revoked session reused", e)
	}
	t.Log("Existing hash, incorrect password, session ownership, password replacement, KYC version, revocation and audit checked; rolling back")
}
