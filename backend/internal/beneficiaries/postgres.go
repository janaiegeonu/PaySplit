package beneficiaries

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/integrations/paystack"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
)

type postgresStore struct {
	pool *pgxpool.Pool
	enc  *security.Encryptor
}

const columns = `id::text,name,category,account_name,bank_name,bank_code,account_number_last4,payment_narration,status,lookup_provider,lookup_environment,account_resolved_at,created_at,updated_at`

type scanner interface{ Scan(...any) error }

func scan(row scanner) (Beneficiary, error) {
	var b Beneficiary
	e := row.Scan(&b.ID, &b.Name, &b.Category, &b.AccountName, &b.BankName, &b.BankCode, &b.Last4, &b.Narration, &b.Status, &b.LookupProvider, &b.LookupEnvironment, &b.ResolvedAt, &b.CreatedAt, &b.UpdatedAt)
	if errors.Is(e, pgx.ErrNoRows) {
		return Beneficiary{}, ErrNotFound
	}
	if e != nil {
		return Beneficiary{}, e
	}
	b.Masked = "******" + b.Last4
	return b, nil
}
func accountAAD(owner, id string) []byte {
	return []byte("paysplit:beneficiary:v1:" + owner + ":" + id)
}
func (s postgresStore) Create(ctx context.Context, owner string, in Input, v paystack.BankResolution) (Beneficiary, error) {
	if !fixture(in.BankCode, in.AccountNumber) || !validResolution(v, in.BankCode, in.AccountNumber) || v.AccountName != in.ConfirmedName {
		return Beneficiary{}, errors.New("invalid sandbox evidence")
	}
	id := uuid.NewString()
	cipher, e := s.enc.Encrypt([]byte(v.AccountNumber), accountAAD(owner, id))
	if e != nil {
		return Beneficiary{}, e
	}
	return scan(s.pool.QueryRow(ctx, `INSERT INTO beneficiaries(id,user_id,name,category,account_name,account_number_ciphertext,account_number_last4,bank_name,bank_code,payment_narration,status,lookup_provider,lookup_environment,account_resolved_at) VALUES($1::text::uuid,$2::text::uuid,$3,$4,$5,$6,$7,$8,$9,$10,'active',$11,'test',NOW()) RETURNING `+columns, id, owner, in.Name, in.Category, v.AccountName, cipher, v.AccountNumber[6:], v.Bank.Name, v.Bank.Code, in.Narration, lookupProvider(in.BankCode, in.AccountNumber)))
}
func (s postgresStore) Get(ctx context.Context, owner, id string) (Beneficiary, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+columns+` FROM beneficiaries WHERE user_id=$1::text::uuid AND id=$2::text::uuid`, owner, id))
}
func (s postgresStore) List(ctx context.Context, owner string, limit, offset int) ([]Beneficiary, error) {
	rows, e := s.pool.Query(ctx, `SELECT `+columns+` FROM beneficiaries WHERE user_id=$1::text::uuid ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`, owner, limit, offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Beneficiary{}
	for rows.Next() {
		b, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, enc *security.Encryptor, client *paystack.Client, appEnv string, requireAuth func(http.Handler) http.Handler, flw ...*flutterwavesandbox.Client) error {
	switch strings.ToLower(strings.TrimSpace(appEnv)) {
	case "dev", "development", "local", "test":
	case "hosted_customer":
		if !hostedassessment.Allowed(pool, appEnv) || os.Getenv("ENABLE_HOSTED_FINANCIAL_CONFIG") != "1" || len(flw) != 1 || flw[0] == nil {
			return errors.New("hosted beneficiary configuration refused")
		}
	default:
		return errors.New("sandbox beneficiary routes disabled outside development/test")
	}
	if router == nil || pool == nil || enc == nil || client == nil || requireAuth == nil {
		return errors.New("beneficiary dependencies required")
	}
	var provider Provider = client
	// Explicit opt-in; never silently replace a failed provider bank directory.
	switch os.Getenv("PAYSTACK_BENEFICIARY_FIXTURE_ONLY") {
	case "1":
		provider = paystack.NewSandboxFixtureLookup(client)
	case "", "0":
	default:
		return errors.New("invalid PAYSTACK_BENEFICIARY_FIXTURE_ONLY setting")
	}
	if len(flw) > 0 && flw[0] != nil && (appEnv == "hosted_customer" || os.Getenv("ENABLE_LOCAL_FLUTTERWAVE_PAYOUTS") == "1") {
		provider = flutterwaveLookup{provider, flw[0]}
	}
	h, e := NewHandler(postgresStore{pool, enc}, provider, func(r *http.Request) (string, bool) {
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			return "", false
		}
		return u.ID.String(), true
	})
	if e != nil {
		return e
	}
	lookupAuth := requireAuth
	if appEnv == "hosted_customer" {
		lookupAuth = func(next http.Handler) http.Handler { return requireAuth(hostedLookupBudget(pool, next)) }
	}
	router.With(lookupAuth).Get("/api/beneficiaries/banks", h.Banks)
	router.With(lookupAuth).Post("/api/beneficiaries/resolve", h.Resolve)
	router.With(lookupAuth).Post("/api/beneficiaries", h.Create)
	router.With(requireAuth).Get("/api/beneficiaries", h.List)
	router.With(requireAuth).Get("/api/beneficiaries/{beneficiaryID}", func(w http.ResponseWriter, r *http.Request) { h.Get(w, r, chi.URLParam(r, "beneficiaryID")) })
	router.With(requireAuth).Put("/api/beneficiaries/{beneficiaryID}", func(w http.ResponseWriter, r *http.Request) { h.Update(w, r, chi.URLParam(r, "beneficiaryID")) })
	router.With(requireAuth).Post("/api/beneficiaries/{beneficiaryID}/archive", func(w http.ResponseWriter, r *http.Request) { h.Archive(w, r, chi.URLParam(r, "beneficiaryID")) })
	router.With(requireAuth).Get("/api/beneficiaries/{beneficiaryID}/activity", func(w http.ResponseWriter, r *http.Request) { h.Activity(w, r, chi.URLParam(r, "beneficiaryID")) })
	return nil
}
