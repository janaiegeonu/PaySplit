package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type closureReviewView struct {
	ID          string     `json:"id,omitempty"`
	Status      string     `json:"status"`
	RequestedAt *time.Time `json:"requestedAt,omitempty"`
}

func (h *Handler) closureReviewGet(w http.ResponseWriter, r *http.Request) {
	accountManagementHeaders(w)
	u, ok := UserFromContext(r.Context())
	if !ok {
		accountManagementFail(w, 401, "Authentication required")
		return
	}
	v := closureReviewView{Status: "not_requested"}
	e := h.service.pool.QueryRow(r.Context(), `SELECT id::text,status,requested_at FROM account_closure_requests WHERE user_id=$1`, u.ID).Scan(&v.ID, &v.Status, &v.RequestedAt)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		accountManagementFail(w, 503, "Review status unavailable")
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}
func (h *Handler) closureReviewPost(w http.ResponseWriter, r *http.Request) {
	accountManagementHeaders(w)
	u, ok := UserFromContext(r.Context())
	if !ok {
		accountManagementFail(w, 401, "Authentication required")
		return
	}
	if !accountManagementOrigin(r) {
		accountManagementFail(w, 403, "Local same-site request required")
		return
	}
	v, e := decodeClosureReview(w, r)
	if e != nil {
		accountManagementFail(w, 400, e.Error())
		return
	}
	ck, e := r.Cookie(h.cookie.Name)
	if e != nil {
		accountManagementFail(w, 401, "Sign in again")
		return
	}
	token, e := hashSessionToken(ck.Value)
	if e != nil {
		accountManagementFail(w, 401, "Sign in again")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	tx, e := h.service.pool.Begin(ctx)
	if e != nil {
		accountManagementFail(w, 503, "Review unavailable")
		return
	}
	defer passwordChangeRollback(tx)
	unavailable := func() {
		accountManagementFail(w, 503, "Request could not be confirmed. Reload its status before retrying.")
	}
	var hash string
	var google bool
	e = tx.QueryRow(ctx, `SELECT password_hash,google_subject IS NOT NULL FROM users WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL FOR UPDATE`, u.ID).Scan(&hash, &google)
	if errors.Is(e, pgx.ErrNoRows) {
		accountManagementFail(w, 401, "Account unavailable")
		return
	}
	if e != nil {
		unavailable()
		return
	}
	if google {
		accountManagementFail(w, 409, "Google reauthentication is not enabled for this operation")
		return
	}
	var live bool
	e = tx.QueryRow(ctx, `SELECT true FROM user_sessions WHERE user_id=$1 AND token_hash=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, u.ID, token).Scan(&live)
	if errors.Is(e, pgx.ErrNoRows) {
		accountManagementFail(w, 401, "Sign in again")
		return
	}
	if e != nil {
		unavailable()
		return
	}
	var recent int64
	e = tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_type='user' AND actor_id=$1 AND action='account_confirmation_failed' AND created_at>clock_timestamp()-interval '15 minutes'`, u.ID).Scan(&recent)
	if e != nil {
		unavailable()
		return
	}
	if recent >= 5 {
		accountManagementFail(w, 429, "Too many incorrect confirmations. Try again after 15 minutes.")
		return
	}
	if !accountManagementPasswordOK(hash, v.CurrentPassword) {
		_, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'account_confirmation_failed','user',$1)`, u.ID)
		if e != nil || tx.Commit(ctx) != nil {
			unavailable()
			return
		}
		accountManagementFail(w, 403, "Current password is incorrect")
		return
	}
	tag, e := tx.Exec(ctx, `INSERT INTO account_closure_requests(user_id) VALUES($1) ON CONFLICT(user_id) DO NOTHING`, u.ID)
	if e != nil {
		unavailable()
		return
	}
	var out closureReviewView
	e = tx.QueryRow(ctx, `SELECT id::text,status,requested_at FROM account_closure_requests WHERE user_id=$1`, u.ID).Scan(&out.ID, &out.Status, &out.RequestedAt)
	if e != nil {
		unavailable()
		return
	}
	if tag.RowsAffected() == 1 {
		_, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'account_closure_review_requested','account_closure_request',$2::text::uuid)`, u.ID, out.ID)
		if e != nil {
			unavailable()
			return
		}
	}
	if tx.Commit(ctx) != nil {
		unavailable()
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}
