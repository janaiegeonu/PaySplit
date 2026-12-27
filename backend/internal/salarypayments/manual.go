package salarypayments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
)

var ErrNoManualFunds = errors.New("No untouched confirmed sandbox salary receipt is eligible for manual execution")
var ErrNoManualRules = errors.New("Activate at least one split rule first")
var ErrReviewChanged = errors.New("Review changed or salary was already processed; review again")

type ManualReview struct {
	PaymentID  string      `json:"paymentId"`
	Reference  string      `json:"reference"`
	ReviewHash string      `json:"reviewHash"`
	Estimate   SplitResult `json:"estimate"`
}

// The review binds the owner, receipt, ledger destination IDs and complete ordered plan.
// It is a consistency check, not an authentication token.
func manualHash(user, payment, balance uuid.UUID, rules []splitRule, plan SplitResult) (string, error) {
	b, e := json.Marshal(struct {
		Version                string
		User, Payment, Balance uuid.UUID
		Rules                  []splitRule
		Plan                   SplitResult
	}{"manual-v1", user, payment, balance, rules, plan})
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// Lock in the same order as the automatic engine. Never trust a browser-supplied balance.
func manualReviewInTx(ctx context.Context, tx pgx.Tx, user, payment uuid.UUID) (ManualReview, uuid.UUID, []splitRule, error) {
	var v ManualReview
	var salary, balance uuid.UUID
	var db string
	if e := tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil {
		return v, balance, nil, e
	}
	if db != "paysplit_dev" && db != "paysplit_test" {
		return v, balance, nil, ErrUnsafeEnvironment
	}
	if e := kyc.RequireSandboxFinancialEligibility(ctx, tx, user, "test"); e != nil {
		return v, balance, nil, e
	}
	e := tx.QueryRow(ctx, `SELECT id FROM salary_accounts WHERE user_id=$1 AND provider='local_sandbox' AND environment='test' AND status='provisioned' AND currency_code='NGN' AND bank_code='SIMULATOR' AND provider_account_id='local-salary-'||id::text AND provisioned_at IS NOT NULL AND octet_length(account_number_ciphertext)>0 FOR UPDATE`, user).Scan(&salary)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, balance, nil, ErrUnavailable
	}
	if e != nil {
		return v, balance, nil, e
	}
	var amount int64
	e = tx.QueryRow(ctx, `SELECT p.id,p.amount_kobo FROM salary_payments p WHERE p.user_id=$1 AND p.salary_account_id=$2 AND ($3::uuid IS NULL OR p.id=$3) AND p.provider='local_sandbox' AND p.environment='sandbox' AND p.payment_origin='admin_sandbox' AND p.status='confirmed' AND p.confirmed_at IS NOT NULL AND p.currency_code='NGN' AND NOT EXISTS(SELECT 1 FROM split_execution_funding f WHERE f.salary_payment_id=p.id) AND NOT EXISTS(SELECT 1 FROM split_executions x WHERE x.salary_payment_id=p.id) ORDER BY p.received_at,p.id LIMIT 1 FOR UPDATE`, user, salary, nullableUUID(payment)).Scan(&payment, &amount)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, balance, nil, ErrNoManualFunds
	}
	if e != nil {
		return v, balance, nil, e
	}
	receipt, e := readReceipt(ctx, tx, user, payment)
	if e != nil {
		return v, balance, nil, e
	}
	if receipt.AmountKobo != amount || Validate(receipt.Reference, amount) != nil {
		return v, balance, nil, ErrSplitState
	}
	e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE salary_account_id=$1 AND user_id=$2 AND account_role='salary_balance' AND status='active' AND currency_code='NGN' AND account_type='liability' AND normal_side='credit' FOR UPDATE`, salary, user).Scan(&balance)
	if e != nil {
		return v, balance, nil, e
	}
	if e = verifySplitFunds(ctx, tx, user, salary, balance, payment, receipt.JournalID, amount); e != nil {
		return v, balance, nil, e
	}
	rules, e := loadSplitRules(ctx, tx, user)
	if e != nil {
		return v, balance, nil, e
	}
	if len(rules) == 0 {
		return v, balance, nil, ErrNoManualRules
	}
	plan, e := planSplit(amount, rules)
	if e != nil {
		return v, balance, nil, e
	}
	plan.ExecutionType = "manual"
	plan.SalaryPaymentID = payment.String()
	hash, e := manualHash(user, payment, balance, rules, plan)
	if e != nil {
		return v, balance, nil, e
	}
	return ManualReview{payment.String(), receipt.Reference, hash, plan}, balance, rules, nil
}
func nullableUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// Receipt is the idempotency key. Identical review retries return the existing
// committed result; an automatic run or a different review is never replayed as manual.
func manualExecuteInTx(ctx context.Context, tx pgx.Tx, user, payment uuid.UUID, hash string) (SplitResult, error) {
	if user == uuid.Nil || payment == uuid.Nil || len(hash) != 64 {
		return SplitResult{}, ErrInvalid
	}
	if _, e := hex.DecodeString(hash); e != nil {
		return SplitResult{}, ErrInvalid
	}
	// Acquire owner lock even for replay, to serialize concurrent requests and auto dispatch.
	if e := kyc.RequireSandboxFinancialEligibility(ctx, tx, user, "test"); e != nil {
		return SplitResult{}, e
	}
	var execution uuid.UUID
	var previousHash string
	e := tx.QueryRow(ctx, `SELECT x.id,COALESCE((SELECT l.metadata->>'reviewHash' FROM audit_logs l WHERE l.entity_type='split_execution' AND l.entity_id=x.id AND l.action='local_sandbox_split' AND l.metadata->>'source'='local_customer_manual' LIMIT 1),'') FROM split_execution_funding f JOIN split_executions x ON x.id=f.execution_id AND x.user_id=f.user_id WHERE f.salary_payment_id=$1 AND f.user_id=$2`, payment, user).Scan(&execution, &previousHash)
	if e == nil {
		if previousHash != hash {
			return SplitResult{}, ErrReviewChanged
		}
		v, e := readSplit(ctx, tx, user, execution)
		if e != nil {
			return v, e
		}
		if v.ExecutionType != "manual" {
			return SplitResult{}, ErrReviewChanged
		}
		v.Replayed = true
		return v, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return SplitResult{}, e
	}
	v, balance, rules, e := manualReviewInTx(ctx, tx, user, payment)
	if e != nil {
		return SplitResult{}, e
	}
	if v.ReviewHash != hash {
		return SplitResult{}, ErrReviewChanged
	}
	result, e := persistSplit(ctx, tx, user, payment, balance, v.Estimate.SalaryAmount, rules, v.Estimate, "manual", "local_customer_manual", hash)
	if e != nil {
		return SplitResult{}, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id,metadata) VALUES('user',$1,'manual_split_confirmed','split_execution',$2::text::uuid,jsonb_build_object('salaryPaymentId',$3::uuid::text,'simulated',true))`, user, result.ID, payment)
	if e != nil {
		return SplitResult{}, e
	}
	return result, nil
}

// Browser mutations accept JSON only and refuse cross-origin browser requests.
// Vite's local proxy rewrites Host; allow its explicitly known development ports.
func manualOriginOK(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	raw := r.Header.Get("Origin")
	if raw == "" {
		return true
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") && (u.Port() == "5173" || u.Port() == "4173" || u.Port() == "8080")
}

func RegisterManualRoutes(router chi.Router, pool *pgxpool.Pool, env string, enabled bool, requireAuth func(http.Handler) http.Handler) error {
	if !enabled {
		return nil
	}
	if router == nil || pool == nil || requireAuth == nil || !AllowedEnvironment(env) || !AllowedDatabase(pool.Config().ConnConfig.Host, pool.Config().ConnConfig.Database) {
		return ErrUnsafeEnvironment
	}
	for _, f := range pool.Config().ConnConfig.Fallbacks {
		if !AllowedDatabase(f.Host, pool.Config().ConnConfig.Database) {
			return ErrUnsafeEnvironment
		}
	}
	return registerManualHandlers(router, pool, requireAuth, manualOriginOK, manualReviewInTx, manualExecuteInTx)
}
func registerManualHandlers(router chi.Router, pool *pgxpool.Pool, requireAuth func(http.Handler) http.Handler, originOK func(*http.Request) bool, review func(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) (ManualReview, uuid.UUID, []splitRule, error), confirm func(context.Context, pgx.Tx, uuid.UUID, uuid.UUID, string) (SplitResult, error)) error {
	r := router.With(requireAuth)
	for _, execute := range []bool{false, true} {
		execute := execute
		path := "/api/split-executions/manual/preview"
		if execute {
			path = "/api/split-executions/manual/confirm"
		}
		r.Post(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			fail := func(code int, msg string) {
				w.WriteHeader(code)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
			}
			u, ok := auth.UserFromContext(r.Context())
			if !ok {
				fail(401, "Authentication is required")
				return
			}
			if !originOK(r) {
				fail(403, "Cross-origin request rejected")
				return
			}
			media, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if e != nil || media != "application/json" {
				fail(415, "JSON required")
				return
			}
			var body struct {
				PaymentID  string `json:"paymentId"`
				ReviewHash string `json:"reviewHash"`
				Confirm    bool   `json:"confirm"`
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
			d.DisallowUnknownFields()
			if e = d.Decode(&body); e != nil {
				fail(400, "Invalid review request")
				return
			}
			var extra any
			if d.Decode(&extra) != io.EOF {
				fail(400, "Invalid review request")
				return
			}
			var payment uuid.UUID
			if execute {
				payment, e = uuid.Parse(body.PaymentID)
				if e != nil || payment == uuid.Nil || !body.Confirm || len(body.ReviewHash) != 64 || strings.ToLower(body.ReviewHash) != body.ReviewHash {
					fail(400, "Explicit review confirmation required")
					return
				}
			} else if body.PaymentID != "" || body.ReviewHash != "" || body.Confirm {
				fail(400, "Preview requires an empty object")
				return
			}
			tx, e := pool.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
			if e != nil {
				fail(503, "Unable to open review")
				return
			}
			defer rollback(tx)
			var out any
			if execute {
				out, e = confirm(r.Context(), tx, u.ID, payment, body.ReviewHash)
			} else {
				out, _, _, e = review(r.Context(), tx, u.ID, uuid.Nil)
			}
			if e != nil {
				switch {
				case errors.Is(e, kyc.ErrFinancialEligibilityRequired):
					fail(403, "Complete required financial verification first")
				case errors.Is(e, ErrNoManualFunds), errors.Is(e, ErrNoManualRules), errors.Is(e, ErrReviewChanged), errors.Is(e, ErrUnavailable), errors.Is(e, ErrSplitFunds), errors.Is(e, ErrHostedManualPayoutDisabled), errors.Is(e, pgx.ErrNoRows):
					if errors.Is(e, pgx.ErrNoRows) {
						fail(409, "Provisioned salary account or receipt unavailable")
					} else {
						fail(409, e.Error())
					}
				case errors.Is(e, ErrInvalid):
					fail(400, "Invalid confirmation")
				default:
					fail(503, "Unable to safely establish or process the review")
				}
				return
			}
			if e = tx.Commit(r.Context()); e != nil {
				fail(503, "Outcome not confirmed; retry the identical review or check history")
				return
			}
			_ = json.NewEncoder(w).Encode(out)
		})
	}
	return nil
}
