package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"golang.org/x/crypto/bcrypt"
)

type postgresStore struct {
	pool        *pgxpool.Pool
	dummy       []byte
	hostedEmail string
}

func allowed(pool *pgxpool.Pool, env string) bool {
	if pool == nil || !salarypayments.AllowedEnvironment(env) {
		return false
	}
	c := pool.Config().ConnConfig
	if !salarypayments.AllowedDatabase(c.Host, c.Database) {
		return false
	}
	for _, f := range c.Fallbacks {
		if !salarypayments.AllowedDatabase(f.Host, c.Database) {
			return false
		}
	}
	return true
}
func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}
func audit(ctx context.Context, tx pgx.Tx, adminID, action, resource, target string) error {
	_, e := tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id,metadata) VALUES('admin',NULLIF($1::text,'')::uuid,$2,$3,NULLIF($4::text,'')::uuid,jsonb_build_object('scope',CASE WHEN current_database()='paysplit_assessment' THEN 'hosted_admin_observer' ELSE 'local_admin_observer' END))`, adminID, action, resource, target)
	return e
}
func (s postgresStore) Login(ctx context.Context, email, password, tokenHash string) (Identity, time.Time, error) {
	var a Identity
	var expires time.Time
	var passwordHash, status string
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return a, expires, e
	}
	defer rollback(tx)
	e = tx.QueryRow(ctx, `SELECT id::text,email,first_name,last_name,role,password_hash,status FROM admin_accounts WHERE email=$1 FOR UPDATE`, email).Scan(&a.ID, &a.Email, &a.FirstName, &a.LastName, &a.Role, &passwordHash, &status)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return a, expires, e
	}
	hash := []byte(passwordHash)
	if errors.Is(e, pgx.ErrNoRows) {
		hash = s.dummy
	}
	if s.hostedEmail != "" && a.ID != "" && a.Email == s.hostedEmail {
		var failures int64
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_type='admin' AND actor_id=$1::text::uuid AND action='admin_login_denied' AND created_at>clock_timestamp()-interval '15 minutes'`, a.ID).Scan(&failures); e != nil {
			return a, expires, e
		}
		if failures >= 5 {
			return Identity{}, expires, ErrUnauthorized
		}
	}
	match := bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
	if !match || a.ID == "" || status != "active" || a.Role != "observer" || (s.hostedEmail != "" && a.Email != s.hostedEmail) {
		if e = audit(ctx, tx, a.ID, "admin_login_denied", "admin_account", a.ID); e != nil {
			return a, expires, e
		}
		if e = tx.Commit(ctx); e != nil {
			return a, expires, e
		}
		return Identity{}, expires, ErrUnauthorized
	}
	// Keep at most one active session per administrator; never store the bearer token.
	if _, e = tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at=now() WHERE admin_id=$1::text::uuid AND revoked_at IS NULL`, a.ID); e != nil {
		return a, expires, e
	}
	e = tx.QueryRow(ctx, `INSERT INTO admin_sessions(admin_id,token_hash,expires_at) VALUES($1::text::uuid,$2,now()+interval '2 hours') RETURNING expires_at`, a.ID, tokenHash).Scan(&expires)
	if e != nil {
		return a, expires, e
	}
	if e = audit(ctx, tx, a.ID, "admin_login", "admin_account", a.ID); e != nil {
		return a, expires, e
	}
	e = tx.Commit(ctx)
	return a, expires, e
}
func authenticate(ctx context.Context, tx pgx.Tx, tokenHash string) (Identity, error) {
	var a Identity
	// Lock account first (same order as login), then session. Revocation is
	// serialized with an authorized read; disabled accounts fail closed.
	e := tx.QueryRow(ctx, `SELECT a.id::text,a.email,a.first_name,a.last_name,a.role FROM admin_accounts a WHERE a.status='active' AND a.role='observer' AND EXISTS(SELECT 1 FROM admin_sessions s WHERE s.admin_id=a.id AND s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp()) FOR UPDATE`, tokenHash).Scan(&a.ID, &a.Email, &a.FirstName, &a.LastName, &a.Role)
	if errors.Is(e, pgx.ErrNoRows) {
		return a, ErrUnauthorized
	}
	if e != nil {
		return a, e
	}
	var ok bool
	e = tx.QueryRow(ctx, `SELECT true FROM admin_sessions WHERE token_hash=$1 AND admin_id=$2::text::uuid AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, tokenHash, a.ID).Scan(&ok)
	if errors.Is(e, pgx.ErrNoRows) {
		return a, ErrUnauthorized
	}
	return a, e
}
func (s postgresStore) Logout(ctx context.Context, tokenHash string) error {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	a, e := authenticate(ctx, tx, tokenHash)
	if e == nil && s.hostedEmail != "" && a.Email != s.hostedEmail {
		e = ErrUnauthorized
	}
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at=now() WHERE token_hash=$1`, tokenHash); e != nil {
		return e
	}
	if e = audit(ctx, tx, a.ID, "admin_logout", "admin_account", a.ID); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s postgresStore) Read(ctx context.Context, tokenHash string, q Query) (any, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer rollback(tx)
	a, e := authenticate(ctx, tx, tokenHash)
	if e == nil && s.hostedEmail != "" && a.Email != s.hostedEmail {
		e = ErrUnauthorized
	}
	if e != nil {
		return nil, e
	}
	v, e := readResource(ctx, tx, a, q)
	if e != nil {
		return nil, e
	}
	if e = audit(ctx, tx, a.ID, "admin_read", q.Resource, q.ID); e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	return v, nil
}

// CreateAccount is for the explicit local operator command only. No public
// route can create or promote an administrator. Never replace an existing hash.
func CreateAccount(ctx context.Context, pool *pgxpool.Pool, env, email, first, last, password string) (Identity, error) {
	if !allowed(pool, env) {
		return Identity{}, ErrInvalid
	}
	return createAccount(ctx, pool, env, email, first, last, password, false)
}
func CreateHostedAccount(ctx context.Context, pool *pgxpool.Pool, env, email, first, last, password string, payins bool) (Identity, error) {
	if !hostedassessment.Allowed(pool, env) {
		return Identity{}, ErrInvalid
	}
	return createAccount(ctx, pool, env, email, first, last, password, payins)
}
func createAccount(ctx context.Context, pool *pgxpool.Pool, env, email, first, last, password string, payins bool) (Identity, error) {
	var a Identity
	if !ValidEmail(email) || !ValidName(first) || !ValidName(last) || !ValidPassword(password) {
		return a, ErrInvalid
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(password), 12)
	if e != nil {
		return a, e
	}
	tx, e := pool.Begin(ctx)
	if e != nil {
		return a, e
	}
	defer rollback(tx)
	var db string
	if e = tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil {
		return a, e
	}
	if (env == "hosted_customer" && db != "paysplit_assessment") || (env != "hosted_customer" && db != "paysplit_dev" && db != "paysplit_test") {
		return a, ErrInvalid
	}
	e = tx.QueryRow(ctx, `INSERT INTO admin_accounts(email,first_name,last_name,password_hash,can_initiate_payins) VALUES($1,$2,$3,$4,$5) RETURNING id::text,email,first_name,last_name,role`, email, first, last, string(hash), payins).Scan(&a.ID, &a.Email, &a.FirstName, &a.LastName, &a.Role)
	if e != nil {
		return a, e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system',CASE WHEN current_database()='paysplit_assessment' THEN 'hosted_admin_created' ELSE 'local_admin_created' END,'admin_account',$1::text::uuid,jsonb_build_object('databaseRole',current_user,'canInitiatePayins',$2::boolean))`, a.ID, payins); e != nil {
		return a, e
	}
	return a, tx.Commit(ctx)
}

func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, env string) error {
	if router == nil || !allowed(pool, env) {
		return errors.New("admin routes require local development database")
	}
	return registerObserverRoutes(router.With(localOnly), pool, "")
}

// Hosted observer registration is separate from local routes. The outer gate
// enforces the fixed browser Origin; every observer operation checks the token.
func RegisterHostedRoutes(router chi.Router, pool *pgxpool.Pool, env, email string) error {
	if router == nil || !hostedassessment.Allowed(pool, env) || !ValidEmail(email) {
		return ErrInvalid
	}
	return registerObserverRoutes(router, pool, email)
}
func registerObserverRoutes(router chi.Router, pool *pgxpool.Pool, hostedEmail string) error {
	dummy, e := bcrypt.GenerateFromPassword([]byte("unused-dummy-admin-password"), 12)
	if e != nil {
		return e
	}
	h := NewHandler(postgresStore{pool: pool, dummy: dummy, hostedEmail: hostedEmail})
	router.Post("/api/admin/login", h.Login)
	router.Post("/api/admin/logout", h.Logout)
	for _, resource := range []string{"me", "overview", "users", "salary-payments", "audit", "analytics"} {
		res := resource
		router.Get("/api/admin/"+res, func(w http.ResponseWriter, r *http.Request) { h.Read(w, r, res, "") })
	}
	router.Get("/api/admin/users/{userID}", func(w http.ResponseWriter, r *http.Request) { h.Read(w, r, "user", chi.URLParam(r, "userID")) })
	for _, resource := range []string{"wallets", "beneficiaries", "split-rules", "transactions", "split-executions"} {
		res := resource
		router.Get("/api/admin/users/{userID}/"+res, func(w http.ResponseWriter, r *http.Request) { h.Read(w, r, res, chi.URLParam(r, "userID")) })
	}
	router.Get("/api/admin/salary-payments/{paymentID}", func(w http.ResponseWriter, r *http.Request) {
		h.Read(w, r, "salary-payment", chi.URLParam(r, "paymentID"))
	})
	router.Get("/api/admin/split-executions/{executionID}", func(w http.ResponseWriter, r *http.Request) {
		h.Read(w, r, "split-execution", chi.URLParam(r, "executionID"))
	})
	router.Get("/api/admin/split-executions/{executionID}/allocations", func(w http.ResponseWriter, r *http.Request) {
		h.Read(w, r, "allocations", chi.URLParam(r, "executionID"))
	})
	return nil
}
func oneJSON(ctx context.Context, tx pgx.Tx, sql string, args ...any) (json.RawMessage, error) {
	var b []byte
	e := tx.QueryRow(ctx, sql, args...).Scan(&b)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if e != nil {
		return nil, e
	}
	return json.RawMessage(b), nil
}
func pageJSON(ctx context.Context, tx pgx.Tx, q Query, sql string, args ...any) (any, error) {
	rows, e := tx.Query(ctx, sql, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := make([]json.RawMessage, 0, q.Limit+1)
	for rows.Next() {
		var b []byte
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		items = append(items, json.RawMessage(b))
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	more := len(items) > q.Limit
	if more {
		items = items[:q.Limit]
	}
	return map[string]any{"items": items, "limit": q.Limit, "offset": q.Offset, "hasMore": more}, nil
}
