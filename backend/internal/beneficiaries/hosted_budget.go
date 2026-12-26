package beneficiaries

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"net/http"
)

// Reserve provider-call capacity before contacting a provider, across instances/restarts.
// A failed or invalid request still consumes capacity. No account data is recorded.
func hostedLookupBudget(pool *pgxpool.Pool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			reject(w, 401, "Authentication required")
			return
		}
		ctx := r.Context()
		tx, e := pool.Begin(ctx)
		if e != nil {
			reject(w, 503, "Lookup temporarily unavailable")
			return
		}
		defer tx.Rollback(context.Background())
		if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(427531601434)`); e != nil {
			reject(w, 503, "Lookup temporarily unavailable")
			return
		}
		var total, own int64
		if e = tx.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE actor_id=$1) FROM audit_logs WHERE action='hosted_beneficiary_lookup_reserved' AND created_at >= clock_timestamp()-interval '24 hours'`, u.ID).Scan(&total, &own); e != nil {
			reject(w, 503, "Lookup temporarily unavailable")
			return
		}
		if !hostedLookupAvailable(total, own) {
			reject(w, 429, "Sandbox lookup daily limit reached; try again later")
			return
		}
		if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type) VALUES('user',$1,'hosted_beneficiary_lookup_reserved','beneficiary')`, u.ID); e != nil {
			reject(w, 503, "Lookup temporarily unavailable")
			return
		}
		if e = tx.Commit(ctx); e != nil {
			reject(w, 503, "Lookup temporarily unavailable")
			return
		}
		next.ServeHTTP(w, r)
	})
}
