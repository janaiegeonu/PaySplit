package admin

import (
	"context"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/txmail"
	"golang.org/x/crypto/bcrypt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// All mutations and audit records commit together. No customer password or
// financial table is updated. No automatic retry of security email delivery.
func adminReplacePassword(ctx context.Context, tx pgx.Tx, id, hash, action string) error {
	if _, e := tx.Exec(ctx, `UPDATE admin_accounts SET password_hash=$2 WHERE id=$1::text::uuid AND status='active'`, id, hash); e != nil {
		return e
	}
	if _, e := tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at=now() WHERE admin_id=$1::text::uuid AND revoked_at IS NULL`, id); e != nil {
		return e
	}
	if _, e := tx.Exec(ctx, `UPDATE admin_recovery_tokens SET consumed_at=now() WHERE admin_id=$1::text::uuid AND consumed_at IS NULL`, id); e != nil {
		return e
	}
	return audit(ctx, tx, id, action, "admin_account", id)
}
func RegisterSecurityRoutes(router chi.Router, pool *pgxpool.Pool, env string) error {
	if router == nil || !allowed(pool, env) {
		return ErrInvalid
	}
	r := router.With(localOnly, workspaceDirect)
	smtp := txmail.SMTP{Host: os.Getenv("TXMAIL_SMTP_HOST"), Port: os.Getenv("TXMAIL_SMTP_PORT"), From: os.Getenv("TXMAIL_FROM"), Login: os.Getenv("TXMAIL_SMTP_LOGIN"), Password: os.Getenv("TXMAIL_SMTP_KEY")}
	recipient := strings.ToLower(strings.TrimSpace(os.Getenv("TXMAIL_ADMIN_RECOVERY_RECIPIENT")))
	enabled := os.Getenv("ENABLE_LOCAL_ADMIN_RECOVERY") == "1"
	if enabled && (!ValidEmail(recipient) || !smtp.Valid() || pool.Config().ConnConfig.Database != "paysplit_dev") {
		return errors.New("admin recovery requires local development database, designated recipient and valid Brevo SMTP")
	}
	send := func(to, raw string, changed bool) {
		if !enabled || to != recipient {
			return
		}
		msg, e := txmail.AdminRecoveryMessage(smtp.From, to, raw, changed)
		if e == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			e = smtp.Send(ctx, to, msg)
		}
		if e != nil {
			log.Print("[admin-security] mail delivery uncertain")
		} else {
			log.Print("[admin-security] mail accepted by SMTP")
		}
	}
	registerSecurityRoutes(r, pool, recipient, enabled, send, "")
	return nil
}

func registerSecurityRoutes(r chi.Router, pool *pgxpool.Pool, recipient string, enabled bool, send func(string, string, bool), hostedEmail string) {
	budget := &securityBudget{}
	r.Get("/api/admin/security/capability", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]bool{"recoveryEnabled": enabled})
	})
	r.Post("/api/admin/security/password", func(w http.ResponseWriter, r *http.Request) {
		token, ok := tokenFrom(r)
		if !ok {
			handleError(w, ErrUnauthorized)
			return
		}
		v, ok := decodeSecurity(w, r)
		if !ok || !newAdminPasswordOK(v) || !ValidPassword(v.CurrentPassword) || v.Email != "" || v.Token != "" || v.CurrentPassword == v.NewPassword {
			fail(w, 400, "Enter current password, a different matching new password (at least 8 characters, at most 72 bytes), and confirm")
			return
		}
		adminCredentialGate.Lock()
		defer adminCredentialGate.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		tx, e := pool.Begin(ctx)
		if e != nil {
			handleError(w, e)
			return
		}
		defer rollback(tx)
		a, e := authenticate(ctx, tx, token)
		if e == nil && hostedEmail != "" && a.Email != hostedEmail {
			e = ErrUnauthorized
		}
		if e != nil {
			handleError(w, e)
			return
		}
		var hash string
		var n int64
		e = tx.QueryRow(ctx, `SELECT password_hash FROM admin_accounts WHERE id=$1::text::uuid AND status='active' FOR UPDATE`, a.ID).Scan(&hash)
		if e == nil {
			e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_type='admin' AND actor_id=$1::text::uuid AND action IN ('admin_password_confirmation_failed','admin_profile_confirmation_failed') AND created_at>clock_timestamp()-interval '15 minutes'`, a.ID).Scan(&n)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		if n >= 5 {
			fail(w, 429, "Too many failed confirmations. Try later.")
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(v.CurrentPassword)) != nil {
			e = audit(ctx, tx, a.ID, "admin_password_confirmation_failed", "admin_account", a.ID)
			if e == nil {
				e = tx.Commit(ctx)
			}
			if e != nil {
				handleError(w, e)
				return
			}
			fail(w, 403, "Current password incorrect")
			return
		}
		newHash, e := bcrypt.GenerateFromPassword([]byte(v.NewPassword), 12)
		if e == nil {
			e = adminReplacePassword(ctx, tx, a.ID, string(newHash), "admin_password_changed")
		}
		if e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		send(a.Email, "", true)
		reply(w, 200, map[string]bool{"ok": true})
	})
	r.Post("/api/admin/security/recovery/request", func(w http.ResponseWriter, r *http.Request) {
		if !enabled {
			fail(w, 503, "Administrator email recovery is not configured. Contact the trusted operator.")
			return
		}
		if !budget.allow() {
			fail(w, 429, "Try again later")
			return
		}
		v, ok := decodeSecurity(w, r)
		email := strings.ToLower(strings.TrimSpace(v.Email))
		if !ok || !ValidEmail(email) || v.Token != "" || v.CurrentPassword != "" || v.NewPassword != "" || v.ConfirmPassword != "" || v.Confirm {
			fail(w, 400, "Enter a valid admin email")
			return
		}
		// Do not reveal whether the account exists; only the configured mailbox may receive mail.
		if email == recipient {
			func() {
				adminCredentialGate.Lock()
				defer adminCredentialGate.Unlock()
				ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
				defer cancel()
				tx, e := pool.Begin(ctx)
				if e != nil {
					return
				}
				defer rollback(tx)
				var id, hash string
				var n int64
				var recent bool
				e = tx.QueryRow(ctx, `SELECT id::text,password_hash FROM admin_accounts WHERE email=$1 AND status='active' AND role='observer' FOR UPDATE`, email).Scan(&id, &hash)
				if e != nil {
					return
				}
				e = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE created_at>now()-interval '1 hour'),count(*) FILTER(WHERE created_at>now()-interval '5 minutes')>0 FROM admin_recovery_tokens WHERE admin_id=$1::text::uuid`, id).Scan(&n, &recent)
				if e != nil || n >= 3 || recent {
					return
				}
				raw, e := newToken()
				if e != nil {
					return
				}
				_, e = tx.Exec(ctx, `UPDATE admin_recovery_tokens SET consumed_at=now() WHERE admin_id=$1::text::uuid AND consumed_at IS NULL`, id)
				if e != nil {
					return
				}
				_, e = tx.Exec(ctx, `INSERT INTO admin_recovery_tokens(admin_id,token_hash,credential_fingerprint,expires_at) VALUES($1::text::uuid,$2,$3,now()+interval '15 minutes')`, id, hashToken(raw), hashToken(hash))
				if e != nil {
					return
				}
				if e = audit(ctx, tx, id, "admin_recovery_requested", "admin_account", id); e != nil {
					return
				}
				if tx.Commit(ctx) == nil {
					send(email, raw, false)
				}
			}()
		}
		reply(w, 202, map[string]string{"message": "If the designated administrator account is eligible, a recovery email will be sent."})
	})
	r.Post("/api/admin/security/recovery/reset", func(w http.ResponseWriter, r *http.Request) {
		if !enabled {
			fail(w, 503, "Administrator email recovery is not configured")
			return
		}
		if !budget.allow() {
			fail(w, 429, "Try again later")
			return
		}
		v, ok := decodeSecurity(w, r)
		if !ok || !newAdminPasswordOK(v) || !validAdminResetToken(v.Token) || v.Email != "" || v.CurrentPassword != "" {
			fail(w, 400, "Invalid recovery link or password confirmation")
			return
		}
		adminCredentialGate.Lock()
		defer adminCredentialGate.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		tx, e := pool.Begin(ctx)
		if e != nil {
			handleError(w, e)
			return
		}
		defer rollback(tx)
		var id, hash string
		e = tx.QueryRow(ctx, `SELECT id::text,password_hash FROM admin_accounts WHERE email=$1 AND status='active' AND role='observer' FOR UPDATE`, recipient).Scan(&id, &hash)
		if errors.Is(e, pgx.ErrNoRows) {
			fail(w, 400, "Invalid or expired recovery link")
			return
		}
		if e != nil {
			handleError(w, e)
			return
		}
		var valid bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin_recovery_tokens WHERE admin_id=$1::text::uuid AND token_hash=$2 AND credential_fingerprint=$3 AND consumed_at IS NULL AND expires_at>clock_timestamp())`, id, hashToken(v.Token), hashToken(hash)).Scan(&valid)
		if e != nil {
			handleError(w, e)
			return
		}
		if !valid {
			fail(w, 400, "Invalid or expired recovery link")
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(v.NewPassword)) == nil {
			fail(w, 400, "Choose a different password")
			return
		}
		newHash, e := bcrypt.GenerateFromPassword([]byte(v.NewPassword), 12)
		if e == nil {
			e = adminReplacePassword(ctx, tx, id, string(newHash), "admin_password_recovered")
		}
		if e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		send(recipient, "", true)
		reply(w, 200, map[string]bool{"ok": true})
	})
}
