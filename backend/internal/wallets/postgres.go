package wallets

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

const columns = `id::text, name, category, target_amount_kobo, description, status, created_at, updated_at`

type scanner interface{ Scan(...any) error }

func scanWallet(row scanner) (Wallet, error) {
	var w Wallet
	err := row.Scan(&w.ID, &w.Name, &w.Category, &w.TargetAmountKobo, &w.Description, &w.Status, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Wallet{}, ErrNotFound
	}
	return w, err
}
func (s postgresStore) Create(ctx context.Context, owner string, in Input) (Wallet, error) {
	return scanWallet(s.pool.QueryRow(ctx, `INSERT INTO wallets(user_id,name,category,target_amount_kobo,description,status) VALUES($1::text::uuid,$2,$3,$4,$5,'active') RETURNING `+columns, owner, in.Name, in.Category, in.TargetAmountKobo, in.Description))
}
func (s postgresStore) Get(ctx context.Context, owner, id string) (Wallet, error) {
	return scanWallet(s.pool.QueryRow(ctx, `SELECT `+columns+` FROM wallets WHERE user_id=$1::text::uuid AND id=$2::text::uuid`, owner, id))
}
func (s postgresStore) Update(ctx context.Context, owner, id string, in Input) (Wallet, error) {
	return scanWallet(s.pool.QueryRow(ctx, `UPDATE wallets SET name=$3,category=$4,target_amount_kobo=$5,description=$6,updated_at=NOW() WHERE user_id=$1::text::uuid AND id=$2::text::uuid AND status='active' RETURNING `+columns, owner, id, in.Name, in.Category, in.TargetAmountKobo, in.Description))
}
func (s postgresStore) List(ctx context.Context, owner string, limit, offset int) ([]Wallet, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+columns+` FROM wallets WHERE user_id=$1::text::uuid ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`, owner, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Wallet, 0)
	for rows.Next() {
		w, err := scanWallet(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, w)
	}
	return result, rows.Err()
}

// Configuration, financial reads and conservative archiving only. No money movement.
func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || pool == nil || requireAuth == nil {
		return errors.New("wallet route dependencies required")
	}
	h, err := NewHandler(postgresStore{pool}, func(r *http.Request) (string, bool) {
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			return "", false
		}
		return u.ID.String(), true
	})
	if err != nil {
		return err
	}
	router.With(requireAuth).Get("/api/wallets", h.List)
	router.With(requireAuth).Post("/api/wallets", h.Create)
	router.With(requireAuth).Get("/api/wallets/{walletID}", func(w http.ResponseWriter, r *http.Request) { h.Get(w, r, chi.URLParam(r, "walletID")) })
	router.With(requireAuth).Put("/api/wallets/{walletID}", func(w http.ResponseWriter, r *http.Request) { h.Update(w, r, chi.URLParam(r, "walletID")) })
	router.With(requireAuth).Get("/api/wallets/{walletID}/activity", func(w http.ResponseWriter, r *http.Request) { h.Activity(w, r, chi.URLParam(r, "walletID")) })
	router.With(requireAuth).Post("/api/wallets/{walletID}/archive", func(w http.ResponseWriter, r *http.Request) { h.Archive(w, r, chi.URLParam(r, "walletID")) })
	return nil
}
