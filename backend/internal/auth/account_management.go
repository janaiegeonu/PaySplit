package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type accountManagementView struct {
	FirstName      string `json:"firstName"`
	LastName       string `json:"lastName"`
	Email          string `json:"email"`
	PublicID       string `json:"publicId"`
	Country        string `json:"country"`
	Phone          string `json:"phone"`
	Verification   string `json:"verification"`
	Google         bool   `json:"google"`
	NameEditable   bool   `json:"nameEditable"`
	ActiveSessions int64  `json:"activeSessions"`
}

// Account management is restricted to the existing authenticated local sandbox.
// Do not enable this route for a production deployment without a security review.
func (h *Handler) RegisterAccountManagementRoutes(router chi.Router, env string) error {
	if h == nil || h.service == nil || h.service.pool == nil || router == nil {
		return errors.New("account management configuration missing")
	}
	switch env {
	case "local", "development", "dev", "test":
	default:
		return errors.New("account management sandbox only")
	}
	pool := h.service.pool
	cfg := pool.Config().ConnConfig
	local := func(s string) bool {
		return s == "localhost" || s == "127.0.0.1" || s == "::1" || s == "/var/run/postgresql" || s == "/run/postgresql"
	}
	if !local(cfg.Host) || (cfg.Database != "paysplit_dev" && cfg.Database != "paysplit_test") {
		return errors.New("local PaySplit database required")
	}
	for _, f := range cfg.Fallbacks {
		if !local(f.Host) {
			return errors.New("nonlocal database fallback")
		}
	}
	r := router.With(h.RequireAuth)
	r.Get("/api/account-management", h.accountManagementGet)
	r.Put("/api/account-management/name", h.accountManagementMutation(true))
	r.Post("/api/account-management/revoke-sessions", h.accountManagementMutation(false))
	r.Get("/api/account-management/closure-review", h.closureReviewGet)
	r.Post("/api/account-management/closure-review", h.closureReviewPost)
	r.Post("/api/account-management/password", h.changeAccountPassword)
	return h.registerPasswordRecoveryRoutes(router)
}

func accountManagementHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
}
func accountManagementFail(w http.ResponseWriter, code int, msg string) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// A case with any identity attempt or non-initial state requires a reviewed
// identity correction workflow, not an ordinary profile edit.
const accountNameAllowedSQL = `NOT EXISTS (SELECT 1 FROM kyc_attempts a WHERE a.user_id=u.id) AND NOT EXISTS (SELECT 1 FROM kyc_cases k WHERE k.user_id=u.id AND (k.current_attempt_id IS NOT NULL OR k.status<>'not_started')) AND NOT EXISTS (SELECT 1 FROM salary_accounts s WHERE s.user_id=u.id)`

func (h *Handler) accountManagementGet(w http.ResponseWriter, r *http.Request) {
	accountManagementHeaders(w)
	u, ok := UserFromContext(r.Context())
	if !ok {
		accountManagementFail(w, 401, "Authentication required")
		return
	}
	var p accountManagementView
	e := h.service.pool.QueryRow(r.Context(), `SELECT u.first_name,u.last_name,u.email,u.public_id,COALESCE(p.country_code::text,''),COALESCE(p.phone_number,''),COALESCE(k.status::text,'not_started'),u.google_subject IS NOT NULL,(u.google_subject IS NULL AND (`+accountNameAllowedSQL+`)),(SELECT count(*) FROM user_sessions s WHERE s.user_id=u.id AND s.revoked_at IS NULL AND s.expires_at>NOW()) FROM users u LEFT JOIN user_profiles p ON p.user_id=u.id LEFT JOIN kyc_cases k ON k.user_id=u.id WHERE u.id=$1 AND u.account_status='active' AND u.email_verified_at IS NOT NULL`, u.ID).Scan(&p.FirstName, &p.LastName, &p.Email, &p.PublicID, &p.Country, &p.Phone, &p.Verification, &p.Google, &p.NameEditable, &p.ActiveSessions)
	if errors.Is(e, pgx.ErrNoRows) {
		accountManagementFail(w, 401, "Account unavailable")
		return
	}
	if e != nil {
		accountManagementFail(w, 503, "Unable to read account details")
		return
	}
	_ = json.NewEncoder(w).Encode(p)
}

// Per-user row lock serializes confirmation attempts; this is not a substitute for production abuse controls.
// Persist a rolling password-confirmation budget using audit events. A failed
// reauthentication commits only its audit event; no identity or session write.
func (h *Handler) accountManagementMutation(names bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		v, e := decodeAccountManagement(w, r, names)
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
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		tx, e := h.service.pool.Begin(ctx)
		if e != nil {
			accountManagementFail(w, 503, "Unable to open account update")
			return
		}
		defer func() {
			c, stop := context.WithTimeout(context.Background(), 3*time.Second)
			defer stop()
			_ = tx.Rollback(c)
		}()
		fail := func() {
			accountManagementFail(w, 503, "Account update could not be confirmed; reload or sign in again")
		}
		// Match the KYC lock ordering: lock user first, then evaluate current state.
		var hash, first, last string
		var google bool
		e = tx.QueryRow(ctx, `SELECT password_hash,first_name,last_name,google_subject IS NOT NULL FROM users WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL FOR UPDATE`, u.ID).Scan(&hash, &first, &last, &google)
		if errors.Is(e, pgx.ErrNoRows) {
			accountManagementFail(w, 401, "Account unavailable")
			return
		}
		if e != nil {
			fail()
			return
		}
		var live bool
		if e = tx.QueryRow(ctx, `SELECT true FROM user_sessions WHERE user_id=$1 AND token_hash=$2 AND revoked_at IS NULL AND expires_at>NOW() FOR UPDATE`, u.ID, token).Scan(&live); errors.Is(e, pgx.ErrNoRows) {
			accountManagementFail(w, 401, "Sign in again")
			return
		} else if e != nil {
			fail()
			return
		}
		if !live {
			accountManagementFail(w, 401, "Sign in again")
			return
		}
		if google {
			accountManagementFail(w, 409, "This account uses Google sign-in; password confirmation is unavailable")
			return
		}
		var recent int64
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_type='user' AND actor_id=$1 AND action='account_confirmation_failed' AND created_at>NOW()-interval '15 minutes'`, u.ID).Scan(&recent); e != nil {
			fail()
			return
		}
		if recent >= 5 {
			accountManagementFail(w, 429, "Too many incorrect confirmations. Try again after 15 minutes.")
			return
		}
		if !accountManagementPasswordOK(hash, v.CurrentPassword) {
			if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'account_confirmation_failed','user',$1)`, u.ID); e != nil {
				fail()
				return
			}
			if e = tx.Commit(ctx); e != nil {
				fail()
				return
			}
			accountManagementFail(w, 403, "Current password is incorrect")
			return
		}
		action := "account_sessions_revoked"
		if names {
			var allowed bool
			if e = tx.QueryRow(ctx, `SELECT (`+accountNameAllowedSQL+`) FROM users u WHERE u.id=$1`, u.ID).Scan(&allowed); e != nil {
				fail()
				return
			}
			if !allowed {
				accountManagementFail(w, 409, "Identity verification has started. A reviewed identity correction is required.")
				return
			}
			if first == v.FirstName && last == v.LastName {
				accountManagementFail(w, 400, "No name changes to save")
				return
			}
			// Migration 00008 owns identity versioning. Never alter verification evidence.
			if _, e = tx.Exec(ctx, `UPDATE users SET first_name=$2,last_name=$3,updated_at=NOW() WHERE id=$1`, u.ID, v.FirstName, v.LastName); e != nil {
				fail()
				return
			}
			action = "account_name_updated"
		} else {
			if _, e = tx.Exec(ctx, `UPDATE user_sessions SET revoked_at=NOW() WHERE user_id=$1 AND revoked_at IS NULL`, u.ID); e != nil {
				fail()
				return
			}
		}
		if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,$2,'user',$1)`, u.ID, action); e != nil {
			fail()
			return
		}
		if e = tx.Commit(ctx); e != nil {
			fail()
			return
		}
		if !names {
			h.clearSessionCookie(w)
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}
}
