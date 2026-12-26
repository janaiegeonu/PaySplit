package salarypayments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
)

// RegisterRoutes exposes read-only sandbox receipt history to the owner.
// There is deliberately no customer-accessible pay-in or execution endpoint.
func RegisterRoutes(router chi.Router, pool *pgxpool.Pool, env string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || pool == nil || requireAuth == nil || !AllowedEnvironment(env) {
		return ErrUnsafeEnvironment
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
	router.With(requireAuth).Get("/api/salary-payments", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		fail := func(code int, message string) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
		}
		user, ok := auth.UserFromContext(r.Context())
		if !ok {
			fail(401, "Authentication is required")
			return
		}
		limit, offset := 20, 0
		for k, v := range r.URL.Query() {
			if len(v) != 1 {
				fail(400, "Invalid pagination")
				return
			}
			n, e := strconv.Atoi(v[0])
			if e != nil {
				fail(400, "Invalid pagination")
				return
			}
			switch k {
			case "limit":
				limit = n
			case "offset":
				offset = n
			default:
				fail(400, "Invalid pagination")
				return
			}
		}
		if limit < 1 || limit > 100 || offset < 0 || offset > 1000000 {
			fail(400, "Invalid pagination")
			return
		}
		tx, e := pool.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if e != nil {
			fail(500, "Unable to retrieve salary receipts")
			return
		}
		defer rollback(tx)
		rows, e := tx.Query(r.Context(), `SELECT p.id::text,p.provider_payment_reference,t.id::text,j.id::text,p.amount_kobo,t.fee_kobo,p.amount_kobo-t.fee_kobo,p.currency_code::text,p.received_at,p.status,p.provider,p.environment,p.payment_origin FROM salary_payments p JOIN transactions t ON t.salary_payment_id=p.id AND t.user_id=p.user_id JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=p.user_id WHERE p.user_id=$1 AND p.provider IN ('local_sandbox','flutterwave') AND p.environment='sandbox' AND (p.provider='local_sandbox' OR EXISTS(SELECT 1 FROM flutterwave_salary_evidence z WHERE z.salary_payment_id=p.id AND z.gross_kobo=p.amount_kobo AND z.fee_kobo=t.fee_kobo)) AND (p.payment_origin='admin_sandbox' OR (p.provider='flutterwave' AND p.payment_origin='provider')) AND p.currency_code='NGN' AND p.status='confirmed' AND ((p.payment_origin='admin_sandbox' AND t.transaction_type='admin_test_payin') OR (p.provider='flutterwave' AND p.payment_origin='provider' AND t.transaction_type='salary_credit')) AND t.status='succeeded' AND t.amount_kobo=p.amount_kobo AND t.currency_code=p.currency_code AND t.provider=p.provider AND t.provider_environment=p.environment AND t.provider_reference=p.provider_payment_reference AND j.status='posted' AND j.journal_type='salary_receipt' AND j.currency_code=p.currency_code ORDER BY p.received_at DESC,p.id DESC LIMIT $2 OFFSET $3`, user.ID, limit+1, offset)
		if e != nil {
			fail(500, "Unable to retrieve salary receipts")
			return
		}
		receipts := []Receipt{}
		for rows.Next() {
			var v Receipt
			if e = rows.Scan(&v.ID, &v.Reference, &v.TransactionID, &v.JournalID, &v.AmountKobo, &v.FeeKobo, &v.NetKobo, &v.Currency, &v.ReceivedAt, &v.Status, &v.Provider, &v.Environment, &v.PaymentOrigin); e != nil {
				rows.Close()
				fail(500, "Unable to retrieve salary receipts")
				return
			}
			v.Simulated = true
			receipts = append(receipts, v)
		}
		rows.Close()
		if rows.Err() != nil {
			fail(500, "Unable to retrieve salary receipts")
			return
		}
		posted, status, e := readPostedSalaryBalance(r.Context(), tx, user.ID)
		if e != nil {
			fail(500, "Unable to retrieve salary balance")
			return
		}
		if e = tx.Commit(r.Context()); e != nil {
			fail(500, "Unable to retrieve salary receipts")
			return
		}
		more := len(receipts) > limit
		if more {
			receipts = receipts[:limit]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"receipts": receipts, "limit": limit, "offset": offset, "hasMore": more, "currency": "NGN", "environment": "sandbox", "simulated": true, "postedBalanceKobo": posted, "balanceStatus": status, "availableBalanceKobo": nil, "executionEnabled": false, "scope": "confirmed_sandbox_receipts_only"})
	})
	return nil
}

// readPostedSalaryBalance is read-only and uses the receipt snapshot. A fresh
// provisioned account has no ledger row until its first confirmed receipt.
// Never infer zero for an account with financial history or a failed query.
func readPostedSalaryBalance(ctx context.Context, tx pgx.Tx, user uuid.UUID) (*int64, string, error) {
	var posted int64
	err := tx.QueryRow(ctx, `SELECT (SELECT COALESCE(SUM(CASE WHEN e.entry_side='credit' THEN e.amount_kobo ELSE -e.amount_kobo END),0)::bigint FROM ledger_entries e JOIN ledger_journals j ON j.id=e.journal_id AND j.status='posted' AND j.user_id=a.user_id WHERE e.ledger_account_id=a.id) FROM ledger_accounts a JOIN salary_accounts s ON s.id=a.salary_account_id AND s.user_id=a.user_id WHERE a.user_id=$1 AND a.account_role='salary_balance' AND a.account_type='liability' AND a.normal_side='credit' AND a.currency_code='NGN' AND s.provider IN ('local_sandbox','flutterwave') AND s.environment='test'`, user).Scan(&posted)
	if err == nil {
		return &posted, "posted_only", nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, "not_integrated", err
	}
	var empty bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (
 SELECT 1 FROM salary_accounts s WHERE s.user_id=$1 AND s.status='provisioned'
 AND s.provider IN ('local_sandbox','flutterwave') AND s.environment='test' AND s.currency_code='NGN'
 AND NOT EXISTS (SELECT 1 FROM ledger_accounts a WHERE a.user_id=s.user_id AND a.account_role='salary_balance')
 AND NOT EXISTS (SELECT 1 FROM salary_payments p WHERE p.user_id=s.user_id)
 AND NOT EXISTS (SELECT 1 FROM transactions t WHERE t.user_id=s.user_id)
 )`, user).Scan(&empty)
	if err != nil {
		return nil, "not_integrated", err
	}
	if empty {
		zero := int64(0)
		return &zero, "empty_account", nil
	}
	return nil, "not_integrated", nil
}
