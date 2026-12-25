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

func TestRecoveryPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not configured")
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
		t.Fatal("test database required")
	}
	tx, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer passwordChangeRollback(tx)
	id := uuid.New()
	suffix := strings.ReplaceAll(id.String(), "-", "")
	email := suffix + "@example.invalid"
	old, next := "SyntheticOld!234", "SyntheticNew!234"
	hash, e := HashPassword(old)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO users(id,public_id,first_name,last_name,email,password_hash,email_verified_at) VALUES($1,$2,'Synthetic','Recovery',$3,$4,NOW())`, id, "PAY"+suffix[:29], email, hash); e != nil {
		t.Fatal(e)
	}
	_, session, e := generateSessionToken()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `INSERT INTO user_sessions(user_id,token_hash,expires_at) VALUES($1,$2,NOW()+interval '1 hour')`, id, session); e != nil {
		t.Fatal(e)
	}
	token, e := issueRecoveryInTx(ctx, tx, email)
	if e != nil || !recoveryTokenValid(token) {
		t.Fatal("issuance failed", e)
	}
	if second, e := issueRecoveryInTx(ctx, tx, email); e != nil || second != "" {
		t.Fatal("cooldown failed", e)
	}
	digest, e := hashSessionToken(token)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = resetRecoveryInTx(ctx, tx, digest, "other@example.invalid", next); !errors.Is(e, errRecoveryInvalid) {
		t.Fatal("recipient binding", e)
	}
	if _, e = resetRecoveryInTxAllowed(ctx, tx, digest, func(string) bool { return false }, next); !errors.Is(e, errRecoveryInvalid) {
		t.Fatal("hosted denied recipient", e)
	}
	if _, e = resetRecoveryInTxAllowed(ctx, tx, digest, func(candidate string) bool { return candidate == email }, next); e != nil {
		t.Fatal(e)
	}
	if _, e = resetRecoveryInTx(ctx, tx, digest, email, old); !errors.Is(e, errRecoveryInvalid) {
		t.Fatal("replay accepted", e)
	}
	var stored string
	var active int
	if e = tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1`, id).Scan(&stored); e != nil || !accountManagementPasswordOK(stored, next) || accountManagementPasswordOK(stored, old) {
		t.Fatal("password not replaced", e)
	}
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM user_sessions WHERE user_id=$1 AND revoked_at IS NULL`, id).Scan(&active); e != nil || active != 0 {
		t.Fatal("session not revoked", e)
	}
	t.Log("Recovery issuance, cooldown, recipient binding, reset, replay rejection and session revocation verified; rolling back fixtures")
}
