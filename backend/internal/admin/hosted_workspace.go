package admin

import (
	"context"
	"html"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
)

// Uses the already-configured Brevo HTTPS sender. Only the designated admin
// mailbox is eligible; no customer account or customer recovery token is used.
type HostedAdminMailSender interface {
	SendTransactionalHTML(context.Context, string, string, string) error
}

func hostedAdminRecoveryHTML(origin, raw string, changed bool) (string, string, error) {
	if !hostedassessment.ValidOrigin(origin) || (changed && raw != "") || (!changed && !validAdminResetToken(raw)) {
		return "", "", ErrInvalid
	}
	subject := "Reset your PaySplit administrator password"
	text := "A request was made to reset your administrator password. This link expires in 15 minutes and is single-use. If you did not request this, ignore this message."
	action := "Reset administrator password"
	link := origin + "/admin#reset=" + raw
	if changed {
		subject = "Your PaySplit administrator password changed"
		text = "Your administrator password was changed. Previous administrator sessions and recovery links have been revoked. If you did not make this change, contact your trusted assessment operator immediately."
		action = "Sign in to administration"
		link = origin + "/admin"
	}
	body := `<!doctype html><html><body style="margin:0;background:#f3f3eb;font:16px Arial,sans-serif;color:#153f3e"><table role="presentation" width="100%" cellspacing="0" cellpadding="0"><tr><td align="center" style="padding:24px"><table role="presentation" width="100%" style="max-width:560px;background:white;border-radius:16px;overflow:hidden"><tr><td style="background:#123e3d;color:white;padding:28px"><strong style="font-size:24px">Pay<span style="color:#8fe5cf">Split</span></strong><p style="font-size:12px;letter-spacing:2px">ADMINISTRATOR SECURITY</p><h1 style="font-size:27px">` + html.EscapeString(subject) + `</h1></td></tr><tr><td style="padding:28px"><p style="line-height:1.6">` + html.EscapeString(text) + `</p><p style="margin:28px 0"><a href="` + html.EscapeString(link) + `" style="background:#087c78;color:white;text-decoration:none;padding:14px 20px;border-radius:9px;display:inline-block">` + html.EscapeString(action) + `</a></p><p style="font-size:12px;word-break:break-all;color:#48645e">` + html.EscapeString(link) + `</p><p style="font-size:13px">PaySplit assessment sandbox. Never share this email, link or password.</p></td></tr></table></td></tr></table></body></html>`
	return subject, body, nil
}

func RegisterHostedWorkspaceRoutes(router chi.Router, pool *pgxpool.Pool, env, email, origin string, recoveryEnabled, payinEnabled, incomingEnabled, payoutsEnabled bool, sender HostedAdminMailSender) error {
	if router == nil || !hostedassessment.Allowed(pool, env) || !ValidEmail(email) || !hostedassessment.ValidOrigin(origin) || (recoveryEnabled && sender == nil) || (payinEnabled && !incomingEnabled) {
		return ErrInvalid
	}
	// Defense in depth: the hosted gateway also restricts these exact paths,
	// methods, Origin and JSON media type. GET requires an admin bearer token
	// except for the public recovery capability check.
	r := router.With(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			origins := req.Header.Values("Origin")
			if req.Header.Get("Sec-Fetch-Site") == "cross-site" || len(origins) > 1 || (len(origins) == 1 && origins[0] != origin) || (req.Method != "GET" && !hostedassessment.SameOriginJSON(req, origin)) || req.URL.RawQuery != "" {
				fail(w, 403, "Invalid administrator request origin or query")
				return
			}
			next.ServeHTTP(w, req)
		})
	})
	registerWorkspaceProfile(r, pool, email)
	send := func(to, raw string, changed bool) {
		if !recoveryEnabled || sender == nil || to != email {
			return
		}
		subject, body, e := hostedAdminRecoveryHTML(origin, raw, changed)
		if e != nil {
			log.Print("[hosted-admin] recovery message refused")
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if e = sender.SendTransactionalHTML(ctx, to, subject, body); e != nil {
			log.Print("[hosted-admin] security email delivery uncertain")
			return
		}
		log.Print("[hosted-admin] security email accepted by provider")
	}
	registerSecurityRoutes(r, pool, email, recoveryEnabled, send, email)
	r.Get("/api/admin/workspace/capabilities", func(w http.ResponseWriter, req *http.Request) {
		token, ok := tokenFrom(req)
		if !ok {
			handleError(w, ErrUnauthorized)
			return
		}
		ctx := req.Context()
		tx, e := pool.Begin(ctx)
		if e != nil {
			handleError(w, e)
			return
		}
		defer rollback(tx)
		a, e := authenticate(ctx, tx, token)
		if e == nil && a.Email != email {
			e = ErrUnauthorized
		}
		if e != nil {
			handleError(w, e)
			return
		}
		permitted, e := payinPermission(ctx, tx, a)
		if e != nil {
			handleError(w, e)
			return
		}
		if e = audit(ctx, tx, a.ID, "admin_read", "workspace_capabilities", a.ID); e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		reply(w, 200, map[string]any{"admin": a, "databaseReady": true, "incomingConfigured": incomingEnabled, "payoutsConfigured": payoutsEnabled, "payinConfigured": payinEnabled, "canInitiatePayins": permitted, "payinEnabled": incomingEnabled && payinEnabled && permitted, "recoveryEnabled": recoveryEnabled, "sandbox": true, "realMoneyEnabled": false})
	})
	return nil
}
