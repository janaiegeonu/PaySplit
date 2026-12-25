package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	errPasswordChangeSession = errors.New("Sign in again")
	errPasswordChangeGoogle  = errors.New("Manage your password through Google")
	errPasswordChangeRate    = errors.New("Too many incorrect confirmations; try again after 15 minutes")
	errPasswordChangeWrong   = errors.New("Current password is incorrect")
	errPasswordChangeSame    = errors.New("Choose a different password")
)

// Caller owns a read-committed transaction. Lock order: user, session, audit.
// Wrong-password results must be committed only to persist the failed-attempt audit.
func changePasswordInTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, token string, v passwordChangeInput) error {
	var hash string
	var google bool
	e := tx.QueryRow(ctx, `SELECT password_hash,google_subject IS NOT NULL FROM users WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL FOR UPDATE`, id).Scan(&hash, &google)
	if errors.Is(e, pgx.ErrNoRows) {
		return errPasswordChangeSession
	}
	if e != nil {
		return e
	}
	if google {
		return errPasswordChangeGoogle
	}
	var live bool
	e = tx.QueryRow(ctx, `SELECT true FROM user_sessions WHERE user_id=$1 AND token_hash=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, id, token).Scan(&live)
	if errors.Is(e, pgx.ErrNoRows) {
		return errPasswordChangeSession
	}
	if e != nil {
		return e
	}
	if !live {
		return errPasswordChangeSession
	}
	var recent int64
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_type='user' AND actor_id=$1 AND action='account_confirmation_failed' AND created_at>clock_timestamp()-interval '15 minutes'`, id).Scan(&recent); e != nil {
		return e
	}
	if recent >= 5 {
		return errPasswordChangeRate
	}
	if !accountManagementPasswordOK(hash, v.CurrentPassword) {
		_, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'account_confirmation_failed','user',$1)`, id)
		if e != nil {
			return e
		}
		return errPasswordChangeWrong
	}
	if accountManagementPasswordOK(hash, v.NewPassword) {
		return errPasswordChangeSame
	}
	next, e := HashPassword(v.NewPassword)
	if e != nil {
		return e
	}
	if !accountManagementPasswordOK(next, v.NewPassword) {
		return errors.New("password hashing compatibility failure")
	}
	if _, e = tx.Exec(ctx, `UPDATE users SET password_hash=$2,updated_at=NOW() WHERE id=$1`, id, next); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `UPDATE user_sessions SET revoked_at=NOW() WHERE user_id=$1 AND revoked_at IS NULL`, id); e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'account_password_changed','user',$1)`, id)
	return e
}
func (h *Handler) changeAccountPassword(w http.ResponseWriter, r *http.Request) {
	accountManagementHeaders(w)
	u, ok := UserFromContext(r.Context())
	if !ok {
		accountManagementFail(w, 401, "Authentication required")
		return
	}
	if !accountManagementOrigin(r) {
		accountManagementFail(w, 403, "Local same-site JSON request required")
		return
	}
	v, e := decodePasswordChange(w, r)
	if e != nil {
		accountManagementFail(w, 400, e.Error())
		return
	}
	ck, e := r.Cookie(h.cookie.Name)
	if e != nil {
		accountManagementFail(w, 401, "Sign in again")
		return
	}
	token, e := hashSessionToken(ck.Value)
	if e != nil {
		accountManagementFail(w, 401, "Sign in again")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	tx, e := h.service.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if e != nil {
		accountManagementFail(w, 503, "Password change unavailable")
		return
	}
	defer passwordChangeRollback(tx)
	e = changePasswordInTx(ctx, tx, u.ID, token, v)
	if e == nil || errors.Is(e, errPasswordChangeWrong) {
		if tx.Commit(ctx) != nil {
			accountManagementFail(w, 503, "Password change could not be confirmed. Sign in again to check.")
			return
		}
	}
	switch {
	case e == nil:
		h.clearSessionCookie(w)
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case errors.Is(e, errPasswordChangeWrong):
		accountManagementFail(w, 403, e.Error())
	case errors.Is(e, errPasswordChangeSession):
		accountManagementFail(w, 401, e.Error())
	case errors.Is(e, errPasswordChangeGoogle), errors.Is(e, errPasswordChangeSame):
		accountManagementFail(w, 409, e.Error())
	case errors.Is(e, errPasswordChangeRate):
		accountManagementFail(w, 429, e.Error())
	default:
		accountManagementFail(w, 503, "Password change could not be confirmed. Sign in again to check.")
	}
}
func passwordChangeRollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

// A login may have verified an old password before a concurrent change. Recheck
// AFTER the original session insert commits and BEFORE its token is returned to
// the caller. Locking the user serializes with the password change: either the
// check sees the new hash or the later password change revokes the inserted token.
func (s *Service) Login(ctx context.Context, input LoginInput) (*LoginResult, error) {
	result, e := s.loginBeforePasswordRecheck(ctx, input)
	if e != nil {
		return nil, e
	}
	if result == nil {
		return nil, ErrInvalidCredentials
	}
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if e = s.recheckPasswordLogin(checkCtx, result, input.Password); e != nil {
		// The random token has never been returned to the caller. Best-effort cleanup.
		clean, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = s.RevokeSession(clean, result.SessionToken)
		return nil, e
	}
	return result, nil
}
func (s *Service) recheckPasswordLogin(ctx context.Context, result *LoginResult, password string) error {
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if e != nil {
		return e
	}
	defer passwordChangeRollback(tx)
	var hash string
	e = tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL AND google_subject IS NULL FOR UPDATE`, result.UserID).Scan(&hash)
	if errors.Is(e, pgx.ErrNoRows) {
		return ErrInvalidCredentials
	}
	if e != nil {
		return e
	}
	if !accountManagementPasswordOK(hash, password) {
		return ErrInvalidCredentials
	}
	token, e := hashSessionToken(result.SessionToken)
	if e != nil {
		return ErrInvalidCredentials
	}
	var live bool
	e = tx.QueryRow(ctx, `SELECT true FROM user_sessions WHERE user_id=$1 AND token_hash=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, result.UserID, token).Scan(&live)
	if errors.Is(e, pgx.ErrNoRows) {
		return ErrInvalidCredentials
	}
	if e != nil {
		return e
	}
	if !live {
		return ErrInvalidCredentials
	}
	return tx.Commit(ctx)
}
