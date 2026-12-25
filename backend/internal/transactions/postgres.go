package transactions

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
)

type postgresStore struct{ pool *pgxpool.Pool }
type queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

const selectRecord = `SELECT t.id::text,t.reference,t.transaction_type,t.status,t.amount_kobo,t.fee_kobo,t.currency_code::text,t.description,t.source_description,t.destination_description,t.provider,t.provider_environment,t.provider_reference,t.salary_payment_id::text,t.split_execution_id::text,a.split_rule_id::text,a.destination_type_snapshot,a.destination_id_snapshot::text,a.destination_name_snapshot,a.rule_name_snapshot,a.failure_reason,t.reversal_of_transaction_id::text,t.created_at,t.updated_at,t.completed_at,j.id::text,j.journal_type,j.status,j.posted_at
FROM transactions t LEFT JOIN split_allocations a ON a.transaction_id=t.id AND a.user_id=t.user_id LEFT JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=t.user_id`

func scanRecord(row pgx.Row) (Record, error) {
	var r Record
	e := row.Scan(&r.ID, &r.Reference, &r.Type, &r.Status, &r.Amount, &r.Fee, &r.Currency, &r.Description, &r.Source, &r.Destination, &r.Provider, &r.Environment, &r.ProviderReference, &r.SalaryPaymentID, &r.ExecutionID, &r.RuleID, &r.DestinationType, &r.DestinationID, &r.DestinationName, &r.RuleName, &r.FailureReason, &r.ReversalID, &r.CreatedAt, &r.UpdatedAt, &r.CompletedAt, &r.JournalID, &r.JournalType, &r.JournalStatus, &r.PostedAt)
	return r, e
}
func listRecords(ctx context.Context, q queryer, user string, f Filter) ([]Record, error) {
	rows, e := q.Query(ctx, selectRecord+` WHERE t.user_id=$1::text::uuid
 AND ($2::text='' OR t.transaction_type=$2::text)
 AND ($3::text='' OR t.status=$3::text)
 AND ($4::text='' OR strpos(lower(t.reference),lower($4::text))>0 OR strpos(lower(COALESCE(t.description,'')),lower($4::text))>0)
 AND ($5::timestamptz IS NULL OR t.created_at >= $5::timestamptz)
 AND ($6::timestamptz IS NULL OR t.created_at < $6::timestamptz)
 AND ($7::text='' OR (a.destination_type_snapshot='wallet' AND a.destination_id_snapshot::text=$7::text) OR EXISTS(SELECT 1 FROM ledger_entries le JOIN ledger_accounts la ON la.id=le.ledger_account_id WHERE le.journal_id=j.id AND la.user_id=t.user_id AND la.wallet_id::text=$7::text))
 AND ($8::text='' OR (a.destination_type_snapshot='beneficiary' AND a.destination_id_snapshot::text=$8::text))
 ORDER BY t.created_at DESC,t.id DESC LIMIT $9 OFFSET $10`, user, f.Type, f.Status, f.Search, f.From, f.Until, f.Wallet, f.Beneficiary, f.Limit+1, f.Offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		r, e := scanRecord(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func getRecord(ctx context.Context, q queryer, user, id string) (Record, error) {
	r, e := scanRecord(q.QueryRow(ctx, selectRecord+` WHERE t.user_id=$1::text::uuid AND t.id=$2::text::uuid`, user, id))
	if errors.Is(e, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	return r, e
}
func (s postgresStore) List(ctx context.Context, user string, f Filter) ([]Record, error) {
	return listRecords(ctx, s.pool, user, f)
}
func (s postgresStore) Get(ctx context.Context, user, id string) (Record, error) {
	return getRecord(ctx, s.pool, user, id)
}

// This scope deliberately excludes non-local and untagged records. A combined
// liability statement is not a bank statement or a spendable-balance claim.
const statementFrom = ` FROM ledger_entries e JOIN ledger_accounts a ON a.id=e.ledger_account_id AND a.currency_code=e.currency_code JOIN ledger_journals j ON j.id=e.journal_id AND j.user_id=a.user_id AND j.currency_code=e.currency_code JOIN transactions t ON t.id=j.transaction_id AND t.user_id=j.user_id AND t.currency_code=j.currency_code WHERE a.user_id=$1::text::uuid AND a.account_role IN ('salary_balance','wallet_balance') AND a.account_type='liability' AND a.normal_side='credit' AND a.currency_code='NGN' AND j.status='posted' AND t.provider IN ('local_sandbox','flutterwave') AND t.provider_environment='sandbox'`

func readStatement(ctx context.Context, q queryer, user string, f Filter) (Statement, error) {
	s := Statement{Rows: []Movement{}}
	e := q.QueryRow(ctx, `SELECT COALESCE(SUM(CASE WHEN e.entry_side='credit' THEN e.amount_kobo ELSE -e.amount_kobo END),0)::text`+statementFrom+` AND j.posted_at<$2::timestamptz`, user, f.From).Scan(&s.Opening)
	if e != nil {
		return s, e
	}
	rows, e := q.Query(ctx, `SELECT t.reference,t.transaction_type,j.posted_at,COALESCE(SUM(e.amount_kobo) FILTER(WHERE e.entry_side='debit'),0)::bigint,COALESCE(SUM(e.amount_kobo) FILTER(WHERE e.entry_side='credit'),0)::bigint`+statementFrom+` AND j.posted_at >= $2::timestamptz AND j.posted_at < $3::timestamptz GROUP BY j.id,t.reference,t.transaction_type,j.posted_at ORDER BY j.posted_at,j.id LIMIT 5001`, user, f.From, f.Until)
	if e != nil {
		return s, e
	}
	defer rows.Close()
	for rows.Next() {
		var r Movement
		if e = rows.Scan(&r.Reference, &r.Type, &r.PostedAt, &r.Debit, &r.Credit); e != nil {
			return s, e
		}
		s.Rows = append(s.Rows, r)
		if len(s.Rows) > maxRows {
			return s, ErrTooLarge
		}
	}
	return s, rows.Err()
}
func (s postgresStore) Statement(ctx context.Context, user string, f Filter) (Statement, error) {
	tx, e := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return Statement{}, e
	}
	defer tx.Rollback(context.Background())
	v, e := readStatement(ctx, tx, user, f)
	if e != nil {
		return v, e
	}
	return v, tx.Commit(ctx)
}
func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, env string, requireAuth func(http.Handler) http.Handler) error {
	if pool == nil || router == nil || requireAuth == nil || (env != "development" && env != "local" && env != "test") {
		return errors.New("transaction routes require local sandbox configuration")
	}
	return registerReadRoutes(router, pool, requireAuth)
}

// RegisterHostedReadRoutes exposes owner-scoped history only; no execution or pay-in endpoints.
func RegisterHostedReadRoutes(router chi.Router, pool *pgxpool.Pool, env string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || requireAuth == nil || !hostedassessment.Allowed(pool, env) {
		return errors.New("hosted assessment read configuration required")
	}
	return registerReadRoutes(router, pool, requireAuth)
}

func registerReadRoutes(router chi.Router, pool *pgxpool.Pool, requireAuth func(http.Handler) http.Handler) error {
	h := NewHandler(postgresStore{pool}, func(r *http.Request) (string, bool) {
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			return "", false
		}
		return u.ID.String(), true
	})
	router.With(requireAuth).Get("/api/transactions", h.List)
	router.With(requireAuth).Get("/api/transactions/{transactionID}", func(w http.ResponseWriter, r *http.Request) { h.Get(w, r, chi.URLParam(r, "transactionID")) })
	router.With(requireAuth).Get("/api/transactions/{transactionID}/receipt", func(w http.ResponseWriter, r *http.Request) { h.Receipt(w, r, chi.URLParam(r, "transactionID")) })
	router.With(requireAuth).Get("/api/statements", h.Statement)
	return nil
}
