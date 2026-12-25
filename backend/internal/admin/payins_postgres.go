package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"net/http"
)

type payinPostgres struct {
	pool    *pgxpool.Pool
	enabled bool
}
type payinPreview struct {
	UserID       string                           `json:"userId"`
	RequestID    string                           `json:"requestId"`
	AmountKobo   int64                            `json:"amountKobo"`
	ReviewHash   string                           `json:"reviewHash"`
	Simulated    bool                             `json:"simulated"`
	EstimateOnly bool                             `json:"estimateOnly"`
	Preview      salarypayments.AdminPayinPreview `json:"preview"`
}
type payinResult struct {
	ID         string                     `json:"id"`
	AdminID    string                     `json:"adminId"`
	UserID     string                     `json:"userId"`
	RequestID  string                     `json:"requestId"`
	AmountKobo int64                      `json:"amountKobo"`
	Simulated  bool                       `json:"simulated"`
	Replayed   bool                       `json:"replayed"`
	Scope      string                     `json:"scope"`
	Receipt    salarypayments.Receipt     `json:"receipt"`
	Split      salarypayments.SplitResult `json:"split"`
}

func payinPermission(ctx context.Context, tx pgx.Tx, a Identity) (bool, error) {
	var yes bool
	e := tx.QueryRow(ctx, `SELECT can_initiate_payins FROM admin_accounts WHERE id=$1::text::uuid`, a.ID).Scan(&yes)
	return yes, e
}
func payinActor(ctx context.Context, tx pgx.Tx, token string, enabled bool) (Identity, error) {
	a, e := authenticate(ctx, tx, token)
	if e != nil {
		return a, e
	}
	if !enabled {
		return a, ErrPayinDisabled
	}
	yes, e := payinPermission(ctx, tx, a)
	if e != nil {
		return a, e
	}
	if !yes {
		return a, ErrPayinForbidden
	}
	return a, nil
}
func paymentError(e error) error {
	switch {
	case errors.Is(e, kyc.ErrFinancialEligibilityRequired), errors.Is(e, kyc.ErrUserUnavailable):
		return ErrPayinIneligible
	case errors.Is(e, salarypayments.ErrUnavailable), errors.Is(e, salarypayments.ErrSplitFunds), errors.Is(e, salarypayments.ErrSplitState), errors.Is(e, kyc.ErrReconciliationRequired), errors.Is(e, pgx.ErrNoRows):
		return ErrPayinUnavailable
	case errors.Is(e, salarypayments.ErrConflict):
		return ErrPayinConflict
	case errors.Is(e, salarypayments.ErrInvalid):
		return ErrInvalid
	default:
		return e
	}
}
func previewInTx(ctx context.Context, tx pgx.Tx, a Identity, in PayinInput) (payinPreview, error) {
	v := payinPreview{UserID: in.UserID, RequestID: in.RequestID, AmountKobo: in.AmountKobo, Simulated: true, EstimateOnly: true}
	u, e := uuid.Parse(in.UserID)
	if e != nil {
		return v, ErrInvalid
	}
	p, e := salarypayments.PreviewAdminPayinInTx(ctx, tx, u, in.AmountKobo)
	if e != nil {
		return v, paymentError(e)
	}
	v.Preview = p
	// Bind exact reviewed plan and the authenticated actor to the request. No secret
	// or authorization is implied by this checksum; permission is checked separately.
	b, e := json.Marshal(struct {
		AdminID string
		Review  payinPreview
	}{a.ID, v})
	if e != nil {
		return v, e
	}
	sum := sha256.Sum256(b)
	v.ReviewHash = hex.EncodeToString(sum[:])
	return v, nil
}
func (s payinPostgres) PayinCapability(ctx context.Context, token string) (any, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer rollback(tx)
	a, e := authenticate(ctx, tx, token)
	if e != nil {
		return nil, e
	}
	yes, e := payinPermission(ctx, tx, a)
	if e != nil {
		return nil, e
	}
	if e = audit(ctx, tx, a.ID, "admin_read", "payin_capability", ""); e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	return map[string]any{"payinEnabled": s.enabled && yes, "hasPayinPermission": yes, "localFeatureEnabled": s.enabled, "simulated": true, "maxAmountKobo": maxAdminPayinKobo}, nil
}
func (s payinPostgres) PreviewPayin(ctx context.Context, token string, in PayinInput) (any, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer rollback(tx)
	a, e := payinActor(ctx, tx, token, s.enabled)
	if e != nil {
		return nil, e
	}
	var exists bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin_payin_runs WHERE admin_id=$1::text::uuid AND request_id=$2::text::uuid)`, a.ID, in.RequestID).Scan(&exists); e != nil {
		return nil, e
	}
	if exists {
		return nil, ErrPayinConflict
	}
	v, e := previewInTx(ctx, tx, a, in)
	if e != nil {
		return nil, e
	}
	if e = audit(ctx, tx, a.ID, "admin_payin_preview", "user", in.UserID); e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	return v, nil
}

// Caller must hold the authenticated admin account row lock, which serializes
// concurrent requests from that actor. All financial and audit writes are atomic.
func executePayinInTx(ctx context.Context, tx pgx.Tx, a Identity, in PayinInput) (payinResult, bool, error) {
	var out payinResult
	if !in.Confirm || !reviewHashPattern.MatchString(in.ReviewHash) || !validPayinID(in.RequestID) || !validPayinID(in.UserID) || in.AmountKobo < 1 || in.AmountKobo > maxAdminPayinKobo {
		return out, false, ErrInvalid
	}
	var storedUser, storedHash string
	var storedAmount int64
	var raw []byte
	e := tx.QueryRow(ctx, `SELECT user_id::text,amount_kobo,review_hash::text,result FROM admin_payin_runs WHERE admin_id=$1::text::uuid AND request_id=$2::text::uuid`, a.ID, in.RequestID).Scan(&storedUser, &storedAmount, &storedHash, &raw)
	if e == nil {
		if storedUser != in.UserID || storedAmount != in.AmountKobo || storedHash != in.ReviewHash {
			return out, false, ErrPayinConflict
		}
		if e = json.Unmarshal(raw, &out); e != nil {
			return out, false, e
		}
		out.Replayed = true
		if e = audit(ctx, tx, a.ID, "admin_payin_replay", "admin_payin_run", out.ID); e != nil {
			return out, false, e
		}
		return out, true, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return out, false, e
	}
	v, e := previewInTx(ctx, tx, a, in)
	if e != nil {
		return out, false, e
	}
	if v.ReviewHash != in.ReviewHash {
		return out, false, ErrPayinConflict
	}
	user, e := uuid.Parse(in.UserID)
	if e != nil {
		return out, false, ErrInvalid
	}
	run := uuid.New()
	r, s, e := salarypayments.ExecuteAdminPayinInTx(ctx, tx, user, run, in.AmountKobo)
	if e != nil {
		return out, false, paymentError(e)
	}
	out = payinResult{ID: run.String(), AdminID: a.ID, UserID: in.UserID, RequestID: in.RequestID, AmountKobo: in.AmountKobo, Simulated: true, Scope: "committed_local_synthetic_run_snapshot", Receipt: r, Split: s}
	raw, e = json.Marshal(out)
	if e != nil {
		return out, false, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO admin_payin_runs(id,admin_id,request_id,user_id,amount_kobo,review_hash,reference,salary_payment_id,split_execution_id,result) VALUES($1,$2::text::uuid,$3::text::uuid,$4,$5,$6,$7,$8::text::uuid,$9::text::uuid,$10::jsonb)`, run, a.ID, in.RequestID, user, in.AmountKobo, in.ReviewHash, r.Reference, r.ID, s.ID, string(raw))
	if e != nil {
		return out, false, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id,metadata) VALUES('admin',$1::text::uuid,'admin_synthetic_payin','admin_payin_run',$2,jsonb_build_object('userId',$3::uuid::text,'requestId',$4::text,'reference',$5::text,'amountKobo',$6::bigint,'salaryPaymentId',$7::text,'splitExecutionId',$8::text,'simulated',true))`, a.ID, run, user, in.RequestID, r.Reference, in.AmountKobo, r.ID, s.ID)
	return out, false, e
}
func (s payinPostgres) ExecutePayin(ctx context.Context, token string, in PayinInput) (any, bool, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, false, e
	}
	defer rollback(tx)
	a, e := payinActor(ctx, tx, token, s.enabled)
	if e != nil {
		return nil, false, e
	}
	v, replay, e := executePayinInTx(ctx, tx, a, in)
	if e != nil {
		return nil, false, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, false, fmt.Errorf("commit uncertain; retry the identical request ID and review: %w", e)
	}
	return v, replay, nil
}
func (s payinPostgres) ReadPayins(ctx context.Context, token string, q Query) (any, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer rollback(tx)
	a, e := authenticate(ctx, tx, token)
	if e != nil {
		return nil, e
	}
	var v any
	const fields = `jsonb_build_object('id',r.id,'adminId',r.admin_id,'requestId',r.request_id,'userId',r.user_id,'amountKobo',r.amount_kobo,'reference',r.reference,'salaryPaymentId',r.salary_payment_id,'splitExecutionId',r.split_execution_id,'createdAt',r.created_at,'simulated',true,'receiptCurrentStatus',p.status,'splitCurrentStatus',x.status`
	const joins = ` FROM admin_payin_runs r JOIN salary_payments p ON p.id=r.salary_payment_id AND p.user_id=r.user_id JOIN split_executions x ON x.id=r.split_execution_id AND x.user_id=r.user_id `
	if q.ID == "" {
		v, e = pageJSON(ctx, tx, q, `SELECT `+fields+`)`+joins+`ORDER BY r.created_at DESC,r.id DESC LIMIT $1 OFFSET $2`, q.Limit+1, q.Offset)
	} else {
		v, e = oneJSON(ctx, tx, `SELECT `+fields+`,'originalResult',r.result)`+joins+`WHERE r.id=$1::text::uuid`, q.ID)
	}
	if e != nil {
		return nil, e
	}
	if e = audit(ctx, tx, a.ID, "admin_read", "admin_payin_run", q.ID); e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	return v, nil
}

// Register alongside the existing observer routes. Never expose this through a
// public reverse proxy, or enable it in production. No provider calls occur.
func RegisterPayinRoutes(router chi.Router, pool *pgxpool.Pool, env string, enabled bool) error {
	if router == nil || !allowed(pool, env) {
		return ErrInvalid
	}
	h := PayinHandler{store: payinPostgres{pool: pool, enabled: enabled}}
	r := router.With(localOnly)
	r.Get("/api/admin/payin-capability", h.Capability)
	r.Post("/api/admin/payins/preview", func(w http.ResponseWriter, r *http.Request) { h.Submit(w, r, false) })
	r.Post("/api/admin/payins", func(w http.ResponseWriter, r *http.Request) { h.Submit(w, r, true) })
	r.Get("/api/admin/payins", func(w http.ResponseWriter, r *http.Request) { h.Read(w, r, "") })
	r.Get("/api/admin/payins/{runID}", func(w http.ResponseWriter, r *http.Request) { h.Read(w, r, chi.URLParam(r, "runID")) })
	return nil
}
