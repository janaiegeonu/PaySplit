package splitrules

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"os"
)

// pgxpool.Pool and pgx.Tx both implement this interface. Tests use an
// outer transaction so every fixture is rolled back.
type database interface {
	Begin(context.Context) (pgx.Tx, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}
type postgresStore struct{ pool database }

const cols = `id::text,name,destination_type,COALESCE(wallet_id,beneficiary_id)::text,allocation_type,fixed_amount_kobo,percentage_basis_points,priority,status,created_sequence,created_at,updated_at,activated_at,deleted_at,
 COALESCE((SELECT w.name FROM wallets w WHERE w.id=split_rules.wallet_id AND w.user_id=split_rules.user_id),(SELECT b.name FROM beneficiaries b WHERE b.id=split_rules.beneficiary_id AND b.user_id=split_rules.user_id)),
 COALESCE((SELECT w.category FROM wallets w WHERE w.id=split_rules.wallet_id AND w.user_id=split_rules.user_id),(SELECT b.category FROM beneficiaries b WHERE b.id=split_rules.beneficiary_id AND b.user_id=split_rules.user_id))`

func scan(r pgx.Row) (Rule, error) {
	var v Rule
	var priority int16
	var points *int32
	e := r.Scan(&v.ID, &v.Name, &v.DestinationType, &v.DestinationID, &v.AllocationType, &v.FixedAmountKobo, &points, &priority, &v.Status, &v.CreatedSequence, &v.CreatedAt, &v.UpdatedAt, &v.ActivatedAt, &v.DeletedAt, &v.DestinationName, &v.DestinationCategory)
	v.Priority = int(priority)
	if points != nil {
		p := int(*points)
		v.PercentageBasisPoints = &p
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return Rule{}, ErrNotFound
	}
	return v, mapDB(e)
}
func mapDB(e error) error {
	var p *pgconn.PgError
	if errors.As(e, &p) {
		switch p.Code {
		case "23505", "23503", "23514", "40001", "40P01":
			return ErrConflict
		}
	}
	return e
}
func (s postgresStore) Get(ctx context.Context, u, id string) (Rule, error) {
	return scan(s.pool.QueryRow(ctx, `SELECT `+cols+` FROM split_rules WHERE user_id=$1::text::uuid AND id=$2::text::uuid`, u, id))
}
func (s postgresStore) List(ctx context.Context, u, status string, limit, offset int) ([]Rule, error) {
	rows, e := s.pool.Query(ctx, `SELECT `+cols+` FROM split_rules WHERE user_id=$1::text::uuid AND (($2='all' AND status<>'deleted') OR status=$2) ORDER BY priority,created_sequence LIMIT $3 OFFSET $4`, u, status, limit, offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		v, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func lockOwner(ctx context.Context, tx pgx.Tx, u string) error {
	var id string
	e := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id=$1::text::uuid AND account_status='active' AND email_verified_at IS NOT NULL FOR UPDATE`, u).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return e
}
func lockDestination(ctx context.Context, tx pgx.Tx, u string, in Input) error {
	var state string
	var e error
	if in.DestinationType == "wallet" {
		e = tx.QueryRow(ctx, `SELECT status FROM wallets WHERE id=$1::text::uuid AND user_id=$2::text::uuid FOR UPDATE`, in.DestinationID, u).Scan(&state)
	} else {
		e = tx.QueryRow(ctx, `SELECT status FROM beneficiaries WHERE id=$1::text::uuid AND user_id=$2::text::uuid FOR UPDATE`, in.DestinationID, u).Scan(&state)
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return ErrConflict
	}
	if e != nil {
		return e
	}
	if state != "active" {
		return ErrConflict
	}
	return nil
}
func amountArgs(in Input) (any, any) {
	var fixed, points any
	if in.FixedAmountKobo != nil {
		fixed = *in.FixedAmountKobo
	}
	if in.PercentageBasisPoints != nil {
		points = int32(*in.PercentageBasisPoints)
	}
	return fixed, points
}
func (s postgresStore) Create(ctx context.Context, u string, in Input) (Rule, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return Rule{}, e
	}
	defer tx.Rollback(context.Background())
	if e = lockOwner(ctx, tx, u); e != nil {
		return Rule{}, e
	}
	if e = lockDestination(ctx, tx, u, in); e != nil {
		return Rule{}, e
	}
	var wallet, beneficiary any
	if in.DestinationType == "wallet" {
		wallet = in.DestinationID
	} else {
		beneficiary = in.DestinationID
	}
	fixed, points := amountArgs(in)
	v, e := scan(tx.QueryRow(ctx, `INSERT INTO split_rules(user_id,name,destination_type,wallet_id,beneficiary_id,allocation_type,fixed_amount_kobo,percentage_basis_points,priority,status) VALUES($1::text::uuid,$2,$3,$4::text::uuid,$5::text::uuid,$6,$7,$8,$9,'draft') RETURNING `+cols, u, in.Name, in.DestinationType, wallet, beneficiary, in.AllocationType, fixed, points, int16(in.Priority)))
	if e != nil {
		return Rule{}, e
	}
	if e = tx.Commit(ctx); e != nil {
		return Rule{}, mapDB(e)
	}
	return v, nil
}
func (s postgresStore) Change(ctx context.Context, u, id string, ch Change) (Rule, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return Rule{}, e
	}
	defer tx.Rollback(context.Background())
	if e = lockOwner(ctx, tx, u); e != nil {
		return Rule{}, e
	}
	if ch.Action == "activate" {
		var exists bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM split_rules WHERE user_id=$1::text::uuid AND id=$2::text::uuid)`, u, id).Scan(&exists); e != nil {
			return Rule{}, e
		}
		if !exists {
			return Rule{}, ErrNotFound
		}
		owner, e := uuid.Parse(u)
		if e != nil {
			return Rule{}, ErrNotFound
		}
		if e = kyc.RequireSandboxFinancialEligibility(ctx, tx, owner, "test"); e != nil {
			if errors.Is(e, kyc.ErrFinancialEligibilityRequired) {
				return Rule{}, ErrEligibility
			}
			return Rule{}, e
		}
		var salary string
		e = tx.QueryRow(ctx, `SELECT id::text FROM salary_accounts WHERE user_id=$1::text::uuid AND status='provisioned' AND environment='test' AND currency_code='NGN' FOR UPDATE`, u).Scan(&salary)
		if errors.Is(e, pgx.ErrNoRows) {
			return Rule{}, ErrSetup
		}
		if e != nil {
			return Rule{}, e
		}
	}
	old, e := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM split_rules WHERE user_id=$1::text::uuid AND id=$2::text::uuid FOR UPDATE`, u, id))
	if e != nil {
		return Rule{}, e
	}
	if !old.UpdatedAt.Equal(ch.ExpectedUpdatedAt) {
		return Rule{}, ErrConflict
	}
	status, e := nextStatus(old.Status, ch.Action)
	if e != nil {
		return Rule{}, e
	}
	if ch.Action != "delete" {
		if e = lockDestination(ctx, tx, u, old.Input); e != nil {
			return Rule{}, e
		}
	}
	if ch.Action == "activate" && old.DestinationType == "beneficiary" {
		var verified bool
		e = tx.QueryRow(ctx, `SELECT lookup_provider IN ('paystack','flutterwave') AND lookup_environment='test' AND account_resolved_at IS NOT NULL FROM beneficiaries WHERE id=$1::text::uuid AND user_id=$2::text::uuid`, old.DestinationID, u).Scan(&verified)
		if e != nil {
			return Rule{}, e
		}
		if !verified {
			return Rule{}, ErrConflict
		}
	}
	if ch.Action == "edit" || ch.Action == "delete" {
		var pending bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM split_allocations WHERE user_id=$1::text::uuid AND split_rule_id=$2::text::uuid AND status IN ('pending','pending_confirmation'))`, u, id).Scan(&pending)
		if e != nil {
			return Rule{}, e
		}
		if pending {
			return Rule{}, ErrPending
		}
	}
	var v Rule
	if ch.Action == "edit" {
		in := ch.Input
		if old.DestinationType != in.DestinationType || old.DestinationID != in.DestinationID {
			return Rule{}, ErrConflict
		}
		fixed, points := amountArgs(in)
		v, e = scan(tx.QueryRow(ctx, `UPDATE split_rules SET name=$3,allocation_type=$4,fixed_amount_kobo=$5,percentage_basis_points=$6,priority=$7,status='draft',activated_at=NULL,updated_at=GREATEST(clock_timestamp(),updated_at+interval '1 microsecond') WHERE user_id=$1::text::uuid AND id=$2::text::uuid RETURNING `+cols, u, id, in.Name, in.AllocationType, fixed, points, int16(in.Priority)))
	} else {
		v, e = scan(tx.QueryRow(ctx, `UPDATE split_rules SET status=$3::text,activated_at=CASE WHEN $3::text='active' THEN clock_timestamp() ELSE activated_at END,deleted_at=CASE WHEN $3::text='deleted' THEN clock_timestamp() ELSE NULL END,updated_at=GREATEST(clock_timestamp(),updated_at+interval '1 microsecond') WHERE user_id=$1::text::uuid AND id=$2::text::uuid RETURNING `+cols, u, id, status))
	}
	if e != nil {
		return Rule{}, e
	}
	if e = tx.Commit(ctx); e != nil {
		return Rule{}, mapDB(e)
	}
	return v, nil
}

// Sandbox configuration only. No routes in live mode.
func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, appEnv string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || pool == nil || requireAuth == nil || (appEnv != "development" && appEnv != "local" && appEnv != "test" && !(os.Getenv("ENABLE_HOSTED_FINANCIAL_CONFIG") == "1" && hostedassessment.Allowed(pool, appEnv))) {
		return errors.New("sandbox split rule configuration required")
	}
	h, e := NewHandler(postgresStore{pool}, func(r *http.Request) (string, bool) {
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			return "", false
		}
		return u.ID.String(), true
	})
	if e != nil {
		return e
	}
	r := router.With(requireAuth)
	r.Get("/api/split-rules", h.List)
	r.Post("/api/split-rules", h.Create)
	r.Get("/api/split-rules/{ruleID}", func(w http.ResponseWriter, r *http.Request) { h.Get(w, r, chi.URLParam(r, "ruleID")) })
	r.Get("/api/split-rules/{ruleID}/history", func(w http.ResponseWriter, r *http.Request) { h.History(w, r, chi.URLParam(r, "ruleID")) })
	r.Put("/api/split-rules/{ruleID}", func(w http.ResponseWriter, r *http.Request) { h.Modify(w, r, chi.URLParam(r, "ruleID"), "edit") })
	for _, a := range []string{"activate", "pause", "delete"} {
		action := a
		r.Post("/api/split-rules/{ruleID}/"+action, func(w http.ResponseWriter, r *http.Request) { h.Modify(w, r, chi.URLParam(r, "ruleID"), action) })
	}
	return nil
}

func (s postgresStore) History(ctx context.Context, u, id string, limit, offset int) ([]Allocation, error) {
	if _, e := s.Get(ctx, u, id); e != nil {
		return nil, e
	}
	rows, e := s.pool.Query(ctx, `SELECT a.id::text,a.split_execution_id::text,a.transaction_id::text,a.rule_name_snapshot,a.destination_type_snapshot,a.destination_id_snapshot::text,a.destination_name_snapshot,a.allocation_type_snapshot,a.fixed_amount_kobo_snapshot,a.percentage_basis_points_snapshot,a.priority_snapshot,a.requested_amount_kobo,a.allocated_amount_kobo,a.status,t.status,a.created_at FROM split_allocations a LEFT JOIN transactions t ON t.id=a.transaction_id AND t.user_id=a.user_id WHERE a.user_id=$1::text::uuid AND a.split_rule_id=$2::text::uuid ORDER BY a.created_at DESC,a.id DESC LIMIT $3 OFFSET $4`, u, id, limit, offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Allocation{}
	for rows.Next() {
		var a Allocation
		if e = rows.Scan(&a.ID, &a.ExecutionID, &a.TransactionID, &a.RuleName, &a.DestinationType, &a.DestinationID, &a.DestinationName, &a.AllocationType, &a.FixedAmountKobo, &a.PercentageBasisPoints, &a.Priority, &a.RequestedAmountKobo, &a.AllocatedAmountKobo, &a.Status, &a.TransactionStatus, &a.CreatedAt); e != nil {
			return nil, e
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
