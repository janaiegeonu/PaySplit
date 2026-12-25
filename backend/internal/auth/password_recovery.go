package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/txmail"
)

var errRecoveryInvalid = errors.New("Recovery link is invalid, expired or already used")
var errRecoverySame = errors.New("Choose a different password")

// Called by the already local-only account-management route registration.
// A disabled recovery service exposes no usable reset endpoints.
func (h *Handler) registerPasswordRecoveryRoutes(router chi.Router) error {
	if os.Getenv("ENABLE_LOCAL_PASSWORD_RECOVERY") != "1" {
		return nil
	}
	smtp := txmail.SMTP{Host: os.Getenv("TXMAIL_SMTP_HOST"), Port: os.Getenv("TXMAIL_SMTP_PORT"), From: os.Getenv("TXMAIL_FROM"), Login: os.Getenv("TXMAIL_SMTP_LOGIN"), Password: os.Getenv("TXMAIL_SMTP_KEY")}
	recipient := strings.ToLower(strings.TrimSpace(os.Getenv("TXMAIL_RECOVERY_RECIPIENT")))
	if _, e := txmail.Mailbox(recipient); e != nil || !smtp.Valid() {
		return errors.New("password recovery requires valid SMTP configuration and TXMAIL_RECOVERY_RECIPIENT")
	}
	if h.service.pool.Config().ConnConfig.Database != "paysplit_dev" {
		return errors.New("recovery delivery only enabled in paysplit_dev")
	}
	budget := &recoveryBudget{}
	send := func(to, token string, changed bool) {
		msg, e := txmail.RecoveryMessage(smtp.From, to, token, changed)
		if e == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			e = smtp.Send(ctx, to, msg)
		}
		if e != nil {
			log.Print("[recovery] security email delivery uncertain; no automatic resend")
		} else {
			log.Print("[recovery] security email accepted by SMTP")
		}
	}
	guard := func(w http.ResponseWriter, r *http.Request) bool {
		accountManagementHeaders(w)
		if !accountManagementOrigin(r) {
			accountManagementFail(w, 403, "Local same-site JSON request required")
			return false
		}
		if !budget.allow(time.Now()) {
			accountManagementFail(w, 429, "Please try again later")
			return false
		}
		return true
	}
	router.Post("/api/auth/recovery/request", func(w http.ResponseWriter, r *http.Request) {
		if !guard(w, r) {
			return
		}
		var v recoveryRequest
		if recoveryDecode(w, r, &v) != nil {
			accountManagementFail(w, 400, "Invalid recovery request")
			return
		}
		email := strings.ToLower(strings.TrimSpace(v.Email))
		if _, e := txmail.Mailbox(email); e != nil {
			accountManagementFail(w, 400, "Enter a valid email address")
			return
		}
		if email == recipient {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			tx, e := h.service.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
			if e == nil {
				defer passwordChangeRollback(tx)
				var raw string
				raw, e = issueRecoveryInTx(ctx, tx, email)
				if e == nil {
					e = tx.Commit(ctx)
				}
				cancel()
				if e == nil && raw != "" {
					send(email, raw, false)
				}
			} else {
				cancel()
			}
			if e != nil {
				log.Print("[recovery] request unavailable")
			}
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": recoveryGeneric})
	})
	router.Post("/api/auth/recovery/reset", func(w http.ResponseWriter, r *http.Request) {
		if !guard(w, r) {
			return
		}
		var v recoveryReset
		if recoveryDecode(w, r, &v) != nil || !recoveryResetValid(v) {
			accountManagementFail(w, 400, "Use a valid recovery link and matching strong passwords, and confirm the reset")
			return
		}
		digest, e := hashSessionToken(v.Token)
		if e != nil {
			accountManagementFail(w, 400, errRecoveryInvalid.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		tx, e := h.service.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
		if e != nil {
			accountManagementFail(w, 503, "Recovery unavailable")
			return
		}
		defer passwordChangeRollback(tx)
		var to string
		to, e = resetRecoveryInTx(ctx, tx, digest, recipient, v.NewPassword)
		if errors.Is(e, errRecoveryInvalid) || errors.Is(e, errRecoverySame) {
			accountManagementFail(w, 400, e.Error())
			return
		}
		if e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			accountManagementFail(w, 503, "Reset could not be confirmed. Try signing in or request a new link.")
			return
		}
		h.clearSessionCookie(w)
		send(to, "", true)
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})
	return nil
}

// Serialize issuance and consumption on the user row, same as password change.
func issueRecoveryInTx(ctx context.Context, tx pgx.Tx, email string) (string, error) {
	var id uuid.UUID
	var hash string
	e := tx.QueryRow(ctx, `SELECT id,password_hash FROM users WHERE lower(email)=$1 AND account_status='active' AND email_verified_at IS NOT NULL AND google_subject IS NULL FOR UPDATE`, email).Scan(&id, &hash)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	var recent int
	var cooldown bool
	e = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE created_at>clock_timestamp()-interval '1 hour'),COALESCE(bool_or(created_at>clock_timestamp()-interval '5 minutes'),false) FROM password_recovery_requests WHERE user_id=$1`, id).Scan(&recent, &cooldown)
	if e != nil {
		return "", e
	}
	if recent >= 3 || cooldown {
		return "", nil
	}
	raw, digest, e := generateSessionToken()
	if e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, `UPDATE password_recovery_requests SET consumed_at=clock_timestamp() WHERE user_id=$1 AND consumed_at IS NULL`, id); e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO password_recovery_requests(token_hash,user_id,credential_fingerprint,expires_at) VALUES($1,$2,$3,clock_timestamp()+interval '15 minutes')`, digest, id, recoveryFingerprint(hash)); e != nil {
		return "", e
	}
	return raw, nil
}
func resetRecoveryInTx(ctx context.Context, tx pgx.Tx, digest, allowed, newPassword string) (string, error) {
	return resetRecoveryInTxAllowed(ctx, tx, digest, func(email string) bool { return strings.EqualFold(email, allowed) }, newPassword)
}

func resetRecoveryInTxAllowed(ctx context.Context, tx pgx.Tx, digest string, allowed func(string) bool, newPassword string) (string, error) {
	if allowed == nil || !passwordChangeValid(newPassword) {
		return "", errRecoveryInvalid
	}
	var id uuid.UUID
	e := tx.QueryRow(ctx, `SELECT user_id FROM password_recovery_requests WHERE token_hash=$1 AND consumed_at IS NULL AND expires_at>clock_timestamp()`, digest).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", errRecoveryInvalid
	}
	if e != nil {
		return "", e
	}
	var hash, email string
	e = tx.QueryRow(ctx, `SELECT password_hash,email FROM users WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL AND google_subject IS NULL FOR UPDATE`, id).Scan(&hash, &email)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", errRecoveryInvalid
	}
	if e != nil {
		return "", e
	}
	if !allowed(email) {
		return "", errRecoveryInvalid
	}
	var fingerprint string
	e = tx.QueryRow(ctx, `SELECT credential_fingerprint FROM password_recovery_requests WHERE token_hash=$1 AND user_id=$2 AND consumed_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, digest, id).Scan(&fingerprint)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", errRecoveryInvalid
	}
	if e != nil {
		return "", e
	}
	if fingerprint != recoveryFingerprint(hash) {
		return "", errRecoveryInvalid
	}
	if accountManagementPasswordOK(hash, newPassword) {
		return "", errRecoverySame
	}
	next, e := HashPassword(newPassword)
	if e != nil {
		return "", e
	}
	if !accountManagementPasswordOK(next, newPassword) {
		return "", errors.New("password compatibility failure")
	}
	if _, e = tx.Exec(ctx, `UPDATE users SET password_hash=$2,updated_at=NOW() WHERE id=$1`, id, next); e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, `UPDATE password_recovery_requests SET consumed_at=clock_timestamp() WHERE user_id=$1 AND consumed_at IS NULL`, id); e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, `UPDATE user_sessions SET revoked_at=NOW() WHERE user_id=$1 AND revoked_at IS NULL`, id); e != nil {
		return "", e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'account_password_recovered','user',$1)`, id)
	return email, e
}
