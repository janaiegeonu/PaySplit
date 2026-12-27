package admin

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"golang.org/x/crypto/bcrypt"
)

// Explicit operator-only grant/revoke of the existing sandbox pay-in permission.
// No HTTP route, no password change, no activation or role elevation. Require
// both access to the direct assessment database and the current admin password.
func SetHostedPayinPermission(ctx context.Context, pool *pgxpool.Pool, env, email, password string, enable bool) (Identity, error) {
	var a Identity
	if !hostedassessment.Allowed(pool, env) || !ValidEmail(email) || !ValidPassword(password) {
		return a, ErrInvalid
	}
	tx, e := pool.Begin(ctx)
	if e != nil {
		return a, e
	}
	defer rollback(tx)
	var db, hash string
	if e = tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil {
		return a, e
	}
	if db != "paysplit_assessment" {
		return a, ErrInvalid
	}
	e = tx.QueryRow(ctx, `SELECT id::text,email,first_name,last_name,role,password_hash FROM admin_accounts WHERE email=$1 AND status='active' AND role='observer' FOR UPDATE`, email).Scan(&a.ID, &a.Email, &a.FirstName, &a.LastName, &a.Role, &hash)
	if errors.Is(e, pgx.ErrNoRows) {
		return Identity{}, ErrUnauthorized
	}
	if e != nil {
		return a, e
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return Identity{}, ErrUnauthorized
	}
	if _, e = tx.Exec(ctx, `UPDATE admin_accounts SET can_initiate_payins=$2 WHERE id=$1::text::uuid`, a.ID, enable); e != nil {
		return a, e
	}
	if _, e = tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at=now() WHERE admin_id=$1::text::uuid AND revoked_at IS NULL`, a.ID); e != nil {
		return a, e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','hosted_admin_payin_permission_changed','admin_account',$1::text::uuid,jsonb_build_object('databaseRole',current_user,'canInitiatePayins',$2::boolean))`, a.ID, enable); e != nil {
		return a, e
	}
	return a, tx.Commit(ctx)
}
