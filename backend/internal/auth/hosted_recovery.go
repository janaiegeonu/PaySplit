package auth

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"log"
	"mime"
	"net/http"
	"net/url"
	"time"
)

// HostedRecoveryMailer delivers a reset link or a password-changed notice.
type HostedRecoveryMailer interface {
	SendRecovery(context.Context, string, string, bool) error
}

// Only the dedicated TLS-verified assessment database and explicit hosted
// entry point can enable these routes. The original local policy is unchanged.
func (h *Handler) RegisterHostedRecoveryRoutes(router chi.Router, env, origin string, permitted func(string) bool, mailer HostedRecoveryMailer) error {
	if h == nil || h.service == nil || router == nil || permitted == nil || mailer == nil || !hostedassessment.Allowed(h.service.pool, env) {
		return errors.New("hosted recovery configuration refused")
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !h.cookie.Secure || h.cookie.Domain != "" {
		return errors.New("hosted recovery origin or cookie refused")
	}
	// A bounded in-memory queue gives the same immediate response for known and
	// unknown accounts. Restart can drop a queued request; user can retry.
	jobs := make(chan string, 8)
	send := func(to, token string, changed bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if mailer.SendRecovery(ctx, to, token, changed) != nil {
			log.Print("[hosted recovery] security email delivery not confirmed")
		}
	}
	go func() {
		for email := range jobs {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			tx, err := h.service.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
			var raw string
			if err == nil {
				raw, err = issueRecoveryInTx(ctx, tx, email)
				if err == nil {
					err = tx.Commit(ctx)
				}
				passwordChangeRollback(tx)
			}
			cancel()
			if err != nil {
				log.Print("[hosted recovery] request unavailable")
				continue
			}
			if raw != "" {
				send(email, raw, false)
			}
		}
	}()
	budget := &recoveryBudget{}
	guard := func(w http.ResponseWriter, r *http.Request) bool {
		accountManagementHeaders(w)
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			accountManagementFail(w, 403, "Same-origin JSON request required")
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
		email, err := normalizeEmail(v.Email)
		if err != nil {
			accountManagementFail(w, 400, "Enter a valid email address")
			return
		}
		if permitted(email) {
			select {
			case jobs <- email:
			default:
				accountManagementFail(w, 429, "Please try again later")
				return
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
		digest, err := hashSessionToken(v.Token)
		if err != nil {
			accountManagementFail(w, 400, errRecoveryInvalid.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		tx, err := h.service.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
		if err != nil {
			accountManagementFail(w, 503, "Recovery unavailable")
			return
		}
		defer passwordChangeRollback(tx)
		to, err := resetRecoveryInTxAllowed(ctx, tx, digest, permitted, v.NewPassword)
		if errors.Is(err, errRecoveryInvalid) || errors.Is(err, errRecoverySame) {
			accountManagementFail(w, 400, err.Error())
			return
		}
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			accountManagementFail(w, 503, "Reset could not be confirmed. Try signing in or request a new link.")
			return
		}
		h.clearSessionCookie(w)
		send(to, "", true)
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})
	return nil
}
