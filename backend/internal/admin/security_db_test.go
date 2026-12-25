package admin

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"golang.org/x/crypto/bcrypt"
	"os"
	"testing"
	"time"
)

func TestAdminSecurityPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	cfg, e := pgxpool.ParseConfig(url)
	if e != nil || cfg.ConnConfig.Database != "paysplit_test" || !salarypayments.AllowedDatabase(cfg.ConnConfig.Host, cfg.ConnConfig.Database) {
		t.Fatal("local paysplit_test required")
	}
	for _, f := range cfg.ConnConfig.Fallbacks {
		if !salarypayments.AllowedDatabase(f.Host, cfg.ConnConfig.Database) {
			t.Fatal("unsafe fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal("pool unavailable")
	}
	defer p.Close()
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal("database unavailable")
	}
	defer rollback(tx)
	var db string
	if e = tx.QueryRow(ctx, "SELECT current_database()").Scan(&db); e != nil || db != "paysplit_test" {
		t.Fatal("wrong database")
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	id := uuid.NewString()
	old, err := bcrypt.GenerateFromPassword([]byte("OldFixture12!"), 12)
	if err != nil {
		t.Fatal(err)
	}
	next, err := bcrypt.GenerateFromPassword([]byte("NewFixture12!"), 12)
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO admin_accounts(id,email,first_name,last_name,password_hash) VALUES($1::text::uuid,$2,'Test','Admin',$3)`, id, id+"@example.invalid", string(old))
	raw, e := newToken()
	if e != nil {
		t.Fatal(e)
	}
	session := hashToken(raw)
	exec(`INSERT INTO admin_sessions(admin_id,token_hash,expires_at) VALUES($1::text::uuid,$2,now()+interval '1 hour')`, id, session)
	raw, e = newToken()
	if e != nil {
		t.Fatal(e)
	}
	exec(`INSERT INTO admin_recovery_tokens(admin_id,token_hash,credential_fingerprint,expires_at) VALUES($1::text::uuid,$2,$3,now()+interval '15 minutes')`, id, hashToken(raw), hashToken(string(old)))
	if _, e = authenticate(ctx, tx, session); e != nil {
		t.Fatal("fixture authentication failed", e)
	}
	if e = adminReplacePassword(ctx, tx, id, string(next), "admin_password_changed"); e != nil {
		t.Fatal(e)
	}
	var h string
	var sessions, tokens, audits int
	e = tx.QueryRow(ctx, `SELECT password_hash,(SELECT count(*) FROM admin_sessions WHERE admin_id=a.id AND revoked_at IS NULL),(SELECT count(*) FROM admin_recovery_tokens WHERE admin_id=a.id AND consumed_at IS NULL),(SELECT count(*) FROM audit_logs WHERE actor_type='admin' AND actor_id=a.id AND action='admin_password_changed') FROM admin_accounts a WHERE a.id=$1::text::uuid`, id).Scan(&h, &sessions, &tokens, &audits)
	if e != nil || sessions != 0 || tokens != 0 || audits != 1 || bcrypt.CompareHashAndPassword([]byte(h), []byte("NewFixture12!")) != nil || bcrypt.CompareHashAndPassword([]byte(h), []byte("OldFixture12!")) == nil {
		t.Fatal("password/session/recovery/audit invariant failed", e)
	}
	t.Log("Password replaced; sessions revoked; recovery tokens consumed; audit recorded; fixtures rolled back")
}
