package salaryschedule

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
)

type postgresStore struct{ pool *pgxpool.Pool }

func (s postgresStore) GetDay(ctx context.Context, id string) (*int, bool, error) {
	var day *int16
	err := s.pool.QueryRow(ctx, `SELECT expected_salary_day FROM user_profiles WHERE user_id = $1::text::uuid`, id).Scan(&day)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if day == nil {
		return nil, true, nil
	}
	value := int(*day)
	return &value, true, nil
}
func (s postgresStore) SetDay(ctx context.Context, id string, day int) (bool, error) {
	if err := validateDay(day); err != nil {
		return false, err
	}
	result, err := s.pool.Exec(ctx, `UPDATE user_profiles SET expected_salary_day = $2 WHERE user_id = $1::text::uuid`, id, int16(day))
	if err != nil {
		return false, err
	}
	return result.RowsAffected() == 1, nil
}

// RegisterRoutes mounts settings independently of the selected salary account
// provider. The existing authentication middleware remains mandatory.
func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || pool == nil || requireAuth == nil {
		return errors.New("salary schedule route dependencies are required")
	}
	h, err := NewHandler(postgresStore{pool: pool}, func(r *http.Request) (string, bool) {
		user, ok := auth.UserFromContext(r.Context())
		if !ok {
			return "", false
		}
		return user.ID.String(), true
	})
	if err != nil {
		return err
	}
	router.With(requireAuth).Get("/api/salary-schedule", h.Get)
	router.With(requireAuth).Put("/api/salary-schedule", h.Put)
	return nil
}
