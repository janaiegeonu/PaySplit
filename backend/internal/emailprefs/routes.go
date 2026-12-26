package emailprefs

import (
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"net/http"
)

func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, env string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || pool == nil || requireAuth == nil {
		return errors.New("invalid email preferences configuration")
	}
	switch env {
	case "local", "development", "test", "dev":
	default:
		return errors.New("email preferences sandbox only")
	}
	config := pool.Config().ConnConfig
	local := func(h string) bool {
		return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "/var/run/postgresql" || h == "/run/postgresql"
	}
	if !local(config.Host) || (config.Database != "paysplit_dev" && config.Database != "paysplit_test") {
		return errors.New("local PaySplit database required")
	}
	for _, f := range config.Fallbacks {
		if !local(f.Host) {
			return errors.New("nonlocal database fallback")
		}
	}
	return registerPreferenceRoutes(router, pool, requireAuth, mutationAllowed)
}

func RegisterHostedRoutes(router chi.Router, pool *pgxpool.Pool, env, origin string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || requireAuth == nil || !hostedassessment.Allowed(pool, env) || !hostedassessment.ValidOrigin(origin) {
		return errors.New("hosted assessment email preferences configuration required")
	}
	return registerPreferenceRoutes(router, pool, requireAuth, func(r *http.Request) bool { return hostedassessment.SameOriginJSON(r, origin) })
}

func registerPreferenceRoutes(router chi.Router, pool *pgxpool.Pool, requireAuth func(http.Handler) http.Handler, allowMutation func(*http.Request) bool) error {
	r := router.With(requireAuth)
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fail := func(code int, msg string) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
		}
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			fail(401, "Authentication required")
			return
		}
		var p Preferences
		if r.Method == http.MethodPut {
			if !allowMutation(r) {
				fail(403, "Same-origin JSON request required")
				return
			}
			v, err := decode(w, r)
			if err != nil {
				fail(400, err.Error())
				return
			}
			err = pool.QueryRow(r.Context(), `INSERT INTO email_notification_preferences(user_id,salary_received,wallet_receipts,allocation_alerts,monthly_summary)
 SELECT id,$2,$3,$4,$5 FROM users WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL
 ON CONFLICT(user_id) DO UPDATE SET salary_received=EXCLUDED.salary_received,wallet_receipts=EXCLUDED.wallet_receipts,allocation_alerts=EXCLUDED.allocation_alerts,monthly_summary=EXCLUDED.monthly_summary,updated_at=now()
 RETURNING salary_received,wallet_receipts,allocation_alerts,monthly_summary`, u.ID, v.SalaryReceived, v.WalletReceipts, v.AllocationAlerts, v.MonthlySummary).Scan(&p.SalaryReceived, &p.WalletReceipts, &p.AllocationAlerts, &p.MonthlySummary)
			if errors.Is(err, pgx.ErrNoRows) {
				fail(403, "Verified active account required")
				return
			}
			if err != nil {
				fail(503, "Unable to save preferences")
				return
			}
		} else {
			err := pool.QueryRow(r.Context(), `SELECT COALESCE(p.salary_received,false),COALESCE(p.wallet_receipts,false),COALESCE(p.allocation_alerts,false),COALESCE(p.monthly_summary,false) FROM users u LEFT JOIN email_notification_preferences p ON p.user_id=u.id WHERE u.id=$1 AND u.account_status='active' AND u.email_verified_at IS NOT NULL`, u.ID).Scan(&p.SalaryReceived, &p.WalletReceipts, &p.AllocationAlerts, &p.MonthlySummary)
			if errors.Is(err, pgx.ErrNoRows) {
				fail(403, "Verified active account required")
				return
			}
			if err != nil {
				fail(503, "Unable to read preferences")
				return
			}
		}
		_ = json.NewEncoder(w).Encode(p)
	}
	r.Get("/api/email-notification-preferences", handler)
	r.Put("/api/email-notification-preferences", handler)
	return nil
}
