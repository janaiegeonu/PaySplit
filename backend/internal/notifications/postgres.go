package notifications

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
)

type queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type postgresStore struct{ pool *pgxpool.Pool }

const visible = ` FROM local_notification_events e LEFT JOIN notification_preferences p ON p.user_id=e.user_id LEFT JOIN notification_reads r ON r.user_id=e.user_id AND r.event_id=e.event_id WHERE e.user_id=$1::text::uuid AND CASE e.kind WHEN 'salary_received' THEN COALESCE(p.salary_received,true) WHEN 'split_completed' THEN COALESCE(p.split_completed,true) WHEN 'allocation_alert' THEN COALESCE(p.allocation_alerts,true) ELSE false END `

func readPage(ctx context.Context, q queryer, u string, f Filter) (Page, error) {
	p := Page{Notifications: []Event{}}
	if e := q.QueryRow(ctx, `SELECT count(*)`+visible+` AND r.read_at IS NULL`, u).Scan(&p.UnreadCount); e != nil {
		return p, e
	}
	rows, e := q.Query(ctx, `SELECT e.event_id,e.kind,e.title,e.message,e.amount_kobo,e.occurred_at,e.salary_payment_id::text,e.split_execution_id::text,e.allocation_id::text,e.financial_status,r.read_at`+visible+` AND (NOT $2::boolean OR r.read_at IS NULL) ORDER BY e.occurred_at DESC,e.event_id DESC LIMIT $3 OFFSET $4`, u, f.UnreadOnly, f.Limit+1, f.Offset)
	if e != nil {
		return p, e
	}
	defer rows.Close()
	for rows.Next() {
		var v Event
		if e = rows.Scan(&v.ID, &v.Kind, &v.Title, &v.Message, &v.Amount, &v.OccurredAt, &v.SalaryPaymentID, &v.SplitExecutionID, &v.AllocationID, &v.FinancialStatus, &v.ReadAt); e != nil {
			return p, e
		}
		v.Simulated = true
		p.Notifications = append(p.Notifications, v)
	}
	if e = rows.Err(); e != nil {
		return p, e
	}
	p.HasMore = len(p.Notifications) > f.Limit
	if p.HasMore {
		p.Notifications = p.Notifications[:f.Limit]
	}
	return p, nil
}
func (s postgresStore) List(ctx context.Context, u string, f Filter) (Page, error) {
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return Page{}, e
	}
	defer tx.Rollback(context.Background())
	p, e := readPage(ctx, tx, u, f)
	if e != nil {
		return p, e
	}
	return p, tx.Commit(ctx)
}
func preferences(ctx context.Context, q queryer, u string) (Preferences, error) {
	var p Preferences
	e := q.QueryRow(ctx, `SELECT COALESCE(p.salary_received,true),COALESCE(p.split_completed,true),COALESCE(p.allocation_alerts,true) FROM users u LEFT JOIN notification_preferences p ON p.user_id=u.id WHERE u.id=$1::text::uuid`, u).Scan(&p.SalaryReceived, &p.SplitCompleted, &p.AllocationAlerts)
	return p, e
}
func updatePreferences(ctx context.Context, q queryer, u string, p Preferences) (Preferences, error) {
	e := q.QueryRow(ctx, `INSERT INTO notification_preferences(user_id,salary_received,split_completed,allocation_alerts) VALUES($1::text::uuid,$2,$3,$4) ON CONFLICT(user_id) DO UPDATE SET salary_received=EXCLUDED.salary_received,split_completed=EXCLUDED.split_completed,allocation_alerts=EXCLUDED.allocation_alerts,updated_at=NOW() RETURNING salary_received,split_completed,allocation_alerts`, u, p.SalaryReceived, p.SplitCompleted, p.AllocationAlerts).Scan(&p.SalaryReceived, &p.SplitCompleted, &p.AllocationAlerts)
	return p, e
}
func (s postgresStore) Preferences(ctx context.Context, u string) (Preferences, error) {
	return preferences(ctx, s.pool, u)
}
func (s postgresStore) UpdatePreferences(ctx context.Context, u string, p Preferences) (Preferences, error) {
	return updatePreferences(ctx, s.pool, u, p)
}
func markRead(ctx context.Context, q queryer, u, id string) (time.Time, error) {
	var at time.Time
	e := q.QueryRow(ctx, `INSERT INTO notification_reads(user_id,event_id) SELECT e.user_id,e.event_id`+visible+` AND e.event_id=$2 ON CONFLICT(user_id,event_id) DO UPDATE SET read_at=notification_reads.read_at RETURNING read_at`, u, id).Scan(&at)
	if errors.Is(e, pgx.ErrNoRows) {
		e = ErrNotFound
	}
	return at, e
}

// The existing (user_id,event_id) primary key arbitrates concurrent devices.
func claimRead(ctx context.Context, q queryer, u, id string) (bool, error) {
	tag, err := q.Exec(ctx, `INSERT INTO notification_reads(user_id,event_id) SELECT e.user_id,e.event_id`+visible+` AND e.event_id=$2 AND r.read_at IS NULL ON CONFLICT(user_id,event_id) DO NOTHING`, u, id)
	return err == nil && tag.RowsAffected() == 1, err
}
func (s postgresStore) Claim(ctx context.Context, u, id string) (bool, error) {
	return claimRead(ctx, s.pool, u, id)
}
func markAllRead(ctx context.Context, q queryer, u string) (int64, error) {
	tag, e := q.Exec(ctx, `INSERT INTO notification_reads(user_id,event_id) SELECT e.user_id,e.event_id`+visible+` AND r.read_at IS NULL ON CONFLICT(user_id,event_id) DO NOTHING`, u)
	return tag.RowsAffected(), e
}
func (s postgresStore) MarkRead(ctx context.Context, u, id string) (time.Time, error) {
	return markRead(ctx, s.pool, u, id)
}
func (s postgresStore) MarkAllRead(ctx context.Context, u string) (int64, error) {
	return markAllRead(ctx, s.pool, u)
}
func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, env string, requireAuth func(http.Handler) http.Handler) error {
	if pool == nil || router == nil || requireAuth == nil || (env != "development" && env != "local" && env != "test") {
		return errors.New("notification routes require local sandbox configuration")
	}
	h := NewHandler(postgresStore{pool}, func(r *http.Request) (string, bool) {
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			return "", false
		}
		return u.ID.String(), true
	})
	router.With(requireAuth).Get("/api/notifications", h.List)
	router.With(requireAuth).Post("/api/notifications/read-all", h.ReadAll)
	router.With(requireAuth).Post("/api/notifications/{notificationID}/claim", func(w http.ResponseWriter, r *http.Request) { h.Claim(w, r, chi.URLParam(r, "notificationID")) })
	router.With(requireAuth).Post("/api/notifications/{notificationID}/read", func(w http.ResponseWriter, r *http.Request) { h.Read(w, r, chi.URLParam(r, "notificationID")) })
	router.With(requireAuth).Get("/api/notification-preferences", h.GetPreferences)
	router.With(requireAuth).Put("/api/notification-preferences", h.PutPreferences)
	return nil
}

// RegisterHostedReadRoutes exposes notification history only.
func RegisterHostedReadRoutes(router chi.Router, pool *pgxpool.Pool, env string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || requireAuth == nil || !hostedassessment.Allowed(pool, env) {
		return errors.New("hosted assessment read configuration required")
	}
	h := NewHandler(postgresStore{pool}, func(r *http.Request) (string, bool) {
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			return "", false
		}
		return u.ID.String(), true
	})
	router.With(requireAuth).Get("/api/notifications", h.List)
	return nil
}

// RegisterHostedPreferenceRoutes registers only authenticated preference reads and writes.
// Financial events are still derived from the existing ledger-backed view.
func RegisterHostedPreferenceRoutes(router chi.Router, pool *pgxpool.Pool, env, origin string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || requireAuth == nil || !hostedassessment.Allowed(pool, env) || !hostedassessment.ValidOrigin(origin) {
		return errors.New("hosted assessment notification configuration required")
	}
	h := NewHandler(postgresStore{pool}, func(r *http.Request) (string, bool) {
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			return "", false
		}
		return u.ID.String(), true
	})
	protect := func(fn http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !hostedassessment.SameOriginJSON(r, origin) {
				reject(w, 403, "Same-origin JSON request required")
				return
			}
			fn(w, r)
		}
	}
	r := router.With(requireAuth)
	r.Get("/api/notification-preferences", h.GetPreferences)
	r.Put("/api/notification-preferences", protect(h.PutPreferences))
	r.Post("/api/notifications/{notificationID}/claim", protect(func(w http.ResponseWriter, r *http.Request) { h.Claim(w, r, chi.URLParam(r, "notificationID")) }))
	r.Post("/api/notifications/read-all", protect(h.ReadAll))
	return nil
}
