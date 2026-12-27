package admin

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"golang.org/x/crypto/bcrypt"
)

// ResetHostedPassword is operator-only. No HTTP route exposes this operation.
// Never activate disabled accounts or change role or pay-in permissions.
func ResetHostedPassword(ctx context.Context, pool *pgxpool.Pool, env, email, password string) (Identity, error) {
	var a Identity
	if !hostedassessment.Allowed(pool, env) || !ValidEmail(email) || !ValidPassword(password) {
		return a, ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return a, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return a, err
	}
	defer rollback(tx)
	var db string
	if err = tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); err != nil {
		return a, err
	}
	if db != "paysplit_assessment" {
		return a, ErrInvalid
	}
	err = tx.QueryRow(ctx, `SELECT id::text,email,first_name,last_name,role FROM admin_accounts WHERE email=$1 AND status='active' AND role='observer' FOR UPDATE`, email).Scan(&a.ID, &a.Email, &a.FirstName, &a.LastName, &a.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, errors.New("Active hosted administrator not found; verify the configured email or create the account explicitly")
	}
	if err != nil {
		return a, err
	}
	if _, err = tx.Exec(ctx, `UPDATE admin_accounts SET password_hash=$2 WHERE id=$1::text::uuid`, a.ID, string(hash)); err != nil {
		return a, err
	}
	if _, err = tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at=now() WHERE admin_id=$1::text::uuid AND revoked_at IS NULL`, a.ID); err != nil {
		return a, err
	}
	if _, err = tx.Exec(ctx, `UPDATE admin_recovery_tokens SET consumed_at=now() WHERE admin_id=$1::text::uuid AND consumed_at IS NULL`, a.ID); err != nil {
		return a, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','hosted_admin_password_reset','admin_account',$1::text::uuid,jsonb_build_object('databaseRole',current_user))`, a.ID); err != nil {
		return a, err
	}
	return a, tx.Commit(ctx)
}
