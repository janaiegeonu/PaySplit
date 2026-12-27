package admin

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"golang.org/x/crypto/bcrypt"
)

func RegisterWorkspaceRoutes(router chi.Router, pool *pgxpool.Pool, env string, payinEnabled bool) error {
	if router == nil || !allowed(pool, env) {
		return ErrInvalid
	}
	r := router.With(localOnly, workspaceDirect)
	r.Get("/admin", serveWorkspaceAsset("index.html", "text/html; charset=utf-8"))
	r.Get("/admin/", serveWorkspaceAsset("index.html", "text/html; charset=utf-8"))
	r.Get("/admin/assets/app.js", serveWorkspaceAsset("app.js", "application/javascript; charset=utf-8"))
	r.Get("/admin/assets/style.css", serveWorkspaceAsset("style.css", "text/css; charset=utf-8"))
	r.Get("/admin/assets/mark.svg", serveWorkspaceAsset("mark.svg", "image/svg+xml"))
	registerWorkspaceProfile(r, pool, "")
	r.Get("/api/admin/workspace/closure-requests", func(w http.ResponseWriter, r *http.Request) {
		token, ok := tokenFrom(r)
		if !ok {
			handleError(w, ErrUnauthorized)
			return
		}
		q, e := parseQuery(r, "closure-requests", "")
		if e != nil {
			handleError(w, e)
			return
		}
		ctx := r.Context()
		tx, e := pool.Begin(ctx)
		if e != nil {
			handleError(w, e)
			return
		}
		defer rollback(tx)
		a, e := authenticate(ctx, tx, token)
		if e != nil {
			handleError(w, e)
			return
		}
		out, e := pageJSON(ctx, tx, q, `SELECT jsonb_build_object('id',c.id,'userId',c.user_id,'publicId',u.public_id,'status',c.status,'requestedAt',c.requested_at) FROM account_closure_requests c JOIN users u ON u.id=c.user_id ORDER BY c.requested_at DESC,c.id DESC LIMIT $1 OFFSET $2`, q.Limit+1, q.Offset)
		if e == nil {
			e = audit(ctx, tx, a.ID, "admin_read", "account_closure_requests", "")
		}
		if e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		reply(w, 200, out)
	})
	r.Get("/api/admin/workspace/eligibility/{userID}", func(w http.ResponseWriter, r *http.Request) {
		token, ok := tokenFrom(r)
		if !ok {
			handleError(w, ErrUnauthorized)
			return
		}
		id, e := uuid.Parse(chi.URLParam(r, "userID"))
		if e != nil || id == uuid.Nil {
			handleError(w, ErrInvalid)
			return
		}
		ctx := r.Context()
		tx, e := pool.Begin(ctx)
		if e != nil {
			handleError(w, e)
			return
		}
		defer rollback(tx)
		a, e := authenticate(ctx, tx, token)
		if e != nil {
			handleError(w, e)
			return
		}
		yes, e := payinPermission(ctx, tx, a)
		if e != nil {
			handleError(w, e)
			return
		}
		reason := ""
		eligible := false
		if !payinEnabled {
			reason = "Local synthetic pay-ins are disabled"
		} else if !yes {
			reason = "Admin pay-in permission is required"
		} else {
			_, e = salarypayments.PreviewAdminPayinInTx(ctx, tx, id, 1)
			if e == nil {
				eligible = true
			} else {
				switch paymentError(e) {
				case ErrPayinIneligible:
					reason = "Current sandbox KYC eligibility required"
				case ErrPayinUnavailable:
					reason = "Provisioned local salary account or split configuration unavailable"
				default:
					handleError(w, e)
					return
				}
			}
		}
		if e = audit(ctx, tx, a.ID, "admin_read", "payin_eligibility", id.String()); e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		reply(w, 200, map[string]any{"eligible": eligible, "reason": strings.TrimSpace(reason), "simulated": true})
	})
	return nil
}

func registerWorkspaceProfile(r chi.Router, pool *pgxpool.Pool, hostedEmail string) {
	r.Get("/api/admin/workspace/profile", func(w http.ResponseWriter, r *http.Request) {
		token, ok := tokenFrom(r)
		if !ok {
			handleError(w, ErrUnauthorized)
			return
		}
		ctx := r.Context()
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
		var phone string
		e = tx.QueryRow(ctx, `SELECT COALESCE(phone_number,'') FROM admin_accounts WHERE id=$1::text::uuid`, a.ID).Scan(&phone)
		if e == nil {
			e = audit(ctx, tx, a.ID, "admin_read", "admin_profile", a.ID)
		}
		if e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		reply(w, 200, map[string]any{"admin": a, "phone": phone})
	})
	r.Put("/api/admin/workspace/profile", func(w http.ResponseWriter, r *http.Request) {
		token, ok := tokenFrom(r)
		if !ok {
			handleError(w, ErrUnauthorized)
			return
		}
		v, ok := decodeWorkspaceProfile(w, r)
		if !ok {
			fail(w, 400, "Valid names, international phone format and password confirmation required")
			return
		}
		ctx := r.Context()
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
		e = tx.QueryRow(ctx, `SELECT password_hash FROM admin_accounts WHERE id=$1::text::uuid FOR UPDATE`, a.ID).Scan(&hash)
		if e != nil {
			handleError(w, e)
			return
		}
		var n int64
		e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_type='admin' AND actor_id=$1::text::uuid AND action IN ('admin_profile_confirmation_failed','admin_password_confirmation_failed') AND created_at>clock_timestamp()-interval '15 minutes'`, a.ID).Scan(&n)
		if e != nil {
			handleError(w, e)
			return
		}
		if n >= 5 {
			fail(w, 429, "Too many failed confirmations; try again after 15 minutes")
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(v.CurrentPassword)) != nil {
			e = audit(ctx, tx, a.ID, "admin_profile_confirmation_failed", "admin_account", a.ID)
			if e == nil {
				e = tx.Commit(ctx)
			}
			if e != nil {
				handleError(w, e)
				return
			}
			fail(w, 403, "Current password is incorrect")
			return
		}
		_, e = tx.Exec(ctx, `UPDATE admin_accounts SET first_name=$2,last_name=$3,phone_number=NULLIF($4::text,'') WHERE id=$1::text::uuid`, a.ID, v.FirstName, v.LastName, v.Phone)
		if e == nil {
			e = audit(ctx, tx, a.ID, "admin_profile_updated", "admin_account", a.ID)
		}
		if e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	})
}
