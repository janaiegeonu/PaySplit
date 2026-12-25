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

// Read confirmed simulator executions through their immutable funding records.
func readSplit(ctx context.Context, tx pgx.Tx, user, execution uuid.UUID) (SplitResult, error) {
	v := SplitResult{Allocations: []SplitAllocation{}, Simulated: true, Currency: "NGN", ExecutionType: "automatic"}
	e := tx.QueryRow(ctx, `SELECT x.id::text,p.id::text,x.status,x.eligible_amount_kobo,x.percentage_basis_kobo,x.completed_at,x.execution_type FROM split_executions x JOIN split_execution_funding f ON f.execution_id=x.id AND f.user_id=x.user_id JOIN salary_payments p ON p.id=f.salary_payment_id AND p.user_id=x.user_id WHERE x.id=$1 AND x.user_id=$2 AND ((x.execution_type='automatic' AND x.salary_payment_id=p.id) OR (x.execution_type='manual' AND x.salary_payment_id IS NULL)) AND x.percentage_basis_kobo=p.amount_kobo AND f.funded_amount_kobo=x.eligible_amount_kobo AND ((p.provider='local_sandbox' AND x.eligible_amount_kobo=p.amount_kobo) OR (p.provider='flutterwave' AND EXISTS(SELECT 1 FROM flutterwave_salary_evidence z WHERE z.salary_payment_id=p.id AND z.settled_kobo=x.eligible_amount_kobo AND z.gross_kobo=p.amount_kobo))) AND p.environment='sandbox' AND (p.payment_origin='admin_sandbox' OR (p.provider='flutterwave' AND p.payment_origin='provider')) AND p.status='confirmed' AND p.currency_code='NGN' AND x.status IN ('successful','partially_completed','failed','processing','requires_reconciliation') AND EXISTS(SELECT 1 FROM audit_logs l WHERE l.entity_id=x.id AND l.entity_type='split_execution' AND l.action IN ('local_sandbox_split','flutterwave_sandbox_split'))`, execution, user).Scan(&v.ID, &v.SalaryPaymentID, &v.Status, &v.SalaryAmount, &v.PercentageBasis, &v.CompletedAt, &v.ExecutionType)
	if e != nil {
		return SplitResult{}, e
	}
	if v.SalaryAmount <= 0 || v.SalaryAmount > MaxPayinKobo || (v.CompletedAt == nil && v.Status != "processing" && v.Status != "requires_reconciliation") {
		return SplitResult{}, ErrSplitState
	}
	v.Remaining = v.SalaryAmount
	rows, e := tx.Query(ctx, `SELECT id::text,split_rule_id::text,rule_name_snapshot,destination_type_snapshot,destination_id_snapshot::text,destination_name_snapshot,allocation_type_snapshot,fixed_amount_kobo_snapshot,percentage_basis_points_snapshot,priority_snapshot,execution_order,requested_amount_kobo,available_before_kobo,allocated_amount_kobo,status,failure_reason,transaction_id::text,COALESCE((SELECT fee_cap_kobo FROM flutterwave_payouts p WHERE p.allocation_id=split_allocations.id),0),COALESCE((SELECT actual_fee_kobo FROM flutterwave_payouts p WHERE p.allocation_id=split_allocations.id),0),EXISTS(SELECT 1 FROM flutterwave_payouts p WHERE p.allocation_id=split_allocations.id),(SELECT state FROM flutterwave_payouts p WHERE p.allocation_id=split_allocations.id) FROM split_allocations WHERE split_execution_id=$1 AND user_id=$2 ORDER BY execution_order LIMIT 501`, execution, user)
	if e != nil {
		return SplitResult{}, e
	}
	defer rows.Close()
	successes := 0
	pending := 0
	planned := v.SalaryAmount
	for rows.Next() {
		var a SplitAllocation
		var payout bool
		if e = rows.Scan(&a.ID, &a.RuleID, &a.RuleName, &a.DestinationType, &a.DestinationID, &a.DestinationName, &a.AllocationType, &a.Fixed, &a.Points, &a.Priority, &a.Order, &a.Requested, &a.AvailableBefore, &a.Allocated, &a.Status, &a.Reason, &a.TransactionID, &a.FeeReserved, &a.FeePaid, &payout, &a.PayoutState); e != nil {
			return SplitResult{}, e
		}
		if a.Order != len(v.Allocations)+1 || a.AvailableBefore != planned || a.Allocated < 0 || a.Allocated > planned || a.Allocated > a.Requested || len(v.Allocations) >= maxSplitRules {
			return SplitResult{}, ErrSplitState
		}
		if payout {
			if a.DestinationType != "beneficiary" || a.TransactionID == nil || a.Requested <= 0 || a.FeeReserved < 0 || a.FeePaid < 0 || a.FeePaid > a.FeeReserved || a.Requested+a.FeeReserved > planned {
				return SplitResult{}, ErrSplitState
			}
			planned -= a.Requested + a.FeeReserved
			switch a.Status {
			case "pending_confirmation":
				if a.Allocated != a.Requested {
					return SplitResult{}, ErrSplitState
				}
				pending++
				v.ReservedTotal += a.Requested + a.FeeReserved
				v.Remaining -= a.Requested + a.FeeReserved
			case "successful":
				if a.Allocated != a.Requested {
					return SplitResult{}, ErrSplitState
				}
				successes++
				v.BeneficiaryTotal += a.Allocated
				v.PayoutFees += a.FeePaid
				v.Remaining -= a.Allocated + a.FeePaid
			case "failed":
				if a.Allocated != 0 || a.Reason == nil || a.FeePaid != 0 {
					return SplitResult{}, ErrSplitState
				}
			default:
				return SplitResult{}, ErrSplitState
			}
		} else {
			switch a.Status {
			case "successful":
				if a.DestinationType != "wallet" || a.Allocated <= 0 || a.Allocated != a.Requested || a.TransactionID == nil {
					return SplitResult{}, ErrSplitState
				}
				successes++
				v.WalletTotal += a.Allocated
				v.Remaining -= a.Allocated
				planned -= a.Allocated
			case "failed", "skipped_insufficient_funds":
				if a.Allocated != 0 || a.TransactionID != nil || a.Reason == nil {
					return SplitResult{}, ErrSplitState
				}
			default:
				return SplitResult{}, ErrSplitState
			}
		}
		v.Allocations = append(v.Allocations, a)
	}
	if e = rows.Err(); e != nil {
		return SplitResult{}, e
	}
	v.NoApplicableRules = len(v.Allocations) == 0
	expected := "partially_completed"
	if pending > 0 {
		expected = "processing"
	} else if successes == len(v.Allocations) {
		expected = "successful"
	} else if successes == 0 {
		expected = "failed"
	}
	if v.Status != expected {
		return SplitResult{}, ErrSplitState
	}
	return v, nil
}

// RegisterSplitRoutes is read-only, owner-scoped, sandbox-only.
func RegisterSplitRoutes(router chi.Router, pool *pgxpool.Pool, env string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || pool == nil || requireAuth == nil || !AllowedEnvironment(env) {
		return ErrUnsafeEnvironment
	}
	return registerSplitReadRoutes(router, pool, requireAuth)
}

// RegisterHostedSplitReadRoutes exposes owner-scoped history only; no execution or pay-in endpoints.
func RegisterHostedSplitReadRoutes(router chi.Router, pool *pgxpool.Pool, env string, requireAuth func(http.Handler) http.Handler) error {
	if router == nil || requireAuth == nil || !hostedassessment.Allowed(pool, env) {
		return errors.New("hosted assessment read configuration required")
	}
	return registerSplitReadRoutes(router, pool, requireAuth)
}

func registerSplitReadRoutes(router chi.Router, pool *pgxpool.Pool, requireAuth func(http.Handler) http.Handler) error {
	r := router.With(requireAuth)
	fail := func(w http.ResponseWriter, status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
	}
	headers := func(w http.ResponseWriter) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
	}
	r.Get("/api/split-executions/{executionID}", func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			fail(w, 401, "Authentication is required")
			return
		}
		id, e := uuid.Parse(chi.URLParam(r, "executionID"))
		if e != nil || id == uuid.Nil {
			fail(w, 404, "Split execution not found")
			return
		}
		tx, e := pool.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if e != nil {
			fail(w, 500, "Unable to retrieve split execution")
			return
		}
		defer rollback(tx)
		v, e := readSplit(r.Context(), tx, u.ID, id)
		if errors.Is(e, pgx.ErrNoRows) {
			fail(w, 404, "Split execution not found")
			return
		}
		if e != nil {
			fail(w, 500, "Unable to retrieve split execution")
			return
		}
		if e = tx.Commit(r.Context()); e != nil {
			fail(w, 500, "Unable to retrieve split execution")
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	})
	r.Get("/api/split-executions", func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		u, ok := auth.UserFromContext(r.Context())
		if !ok {
			fail(w, 401, "Authentication is required")
			return
		}
		limit, offset := 20, 0
		for k, v := range r.URL.Query() {
			if len(v) != 1 {
				fail(w, 400, "Invalid pagination")
				return
			}
			n, e := strconv.Atoi(v[0])
			if e != nil {
				fail(w, 400, "Invalid pagination")
				return
			}
			switch k {
			case "limit":
				limit = n
			case "offset":
				offset = n
			default:
				fail(w, 400, "Invalid pagination")
				return
			}
		}
		if limit < 1 || limit > 50 || offset < 0 || offset > 1000000 {
			fail(w, 400, "Invalid pagination")
			return
		}
		tx, e := pool.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if e != nil {
			fail(w, 500, "Unable to retrieve split history")
			return
		}
		defer rollback(tx)
		rows, e := tx.Query(r.Context(), `SELECT x.id FROM split_executions x JOIN split_execution_funding f ON f.execution_id=x.id AND f.user_id=x.user_id JOIN salary_payments p ON p.id=f.salary_payment_id AND p.user_id=x.user_id WHERE x.user_id=$1 AND x.execution_type IN ('automatic','manual') AND p.provider IN ('local_sandbox','flutterwave') AND p.environment='sandbox' AND (p.payment_origin='admin_sandbox' OR (p.provider='flutterwave' AND p.payment_origin='provider')) AND p.status='confirmed' AND x.status IN ('successful','partially_completed','failed','processing','requires_reconciliation') AND EXISTS(SELECT 1 FROM audit_logs l WHERE l.entity_id=x.id AND l.entity_type='split_execution' AND l.action IN ('local_sandbox_split','flutterwave_sandbox_split')) ORDER BY x.created_at DESC,x.id DESC LIMIT $2 OFFSET $3`, u.ID, limit+1, offset)
		if e != nil {
			fail(w, 500, "Unable to retrieve split history")
			return
		}
		ids := []uuid.UUID{}
		for rows.Next() {
			var id uuid.UUID
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				fail(w, 500, "Unable to retrieve split history")
				return
			}
			ids = append(ids, id)
		}
		rows.Close()
		if rows.Err() != nil {
			fail(w, 500, "Unable to retrieve split history")
			return
		}
		more := len(ids) > limit
		if more {
			ids = ids[:limit]
		}
		out := []SplitResult{}
		for _, id := range ids {
			v, e := readSplit(r.Context(), tx, u.ID, id)
			if e != nil {
				fail(w, 500, "Unable to retrieve split history")
				return
			}
			v.Allocations = nil
			out = append(out, v)
		}
		if e = tx.Commit(r.Context()); e != nil {
			fail(w, 500, "Unable to retrieve split history")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"executions": out, "limit": limit, "offset": offset, "hasMore": more, "simulated": true, "scope": "sandbox_splits_only"})
	})
	return nil
}
