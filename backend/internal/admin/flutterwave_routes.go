package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"strings"
)

func flwPreview(f *salarypayments.FlutterwaveFlow, ctx context.Context, tx pgx.Tx, a Identity, in PayinInput) (payinPreview, salarypayments.FlutterwaveAccount, error) {
	v := payinPreview{UserID: in.UserID, RequestID: in.RequestID, AmountKobo: in.AmountKobo, Simulated: true, EstimateOnly: true}
	u, e := uuid.Parse(in.UserID)
	if e != nil {
		return v, salarypayments.FlutterwaveAccount{}, ErrInvalid
	}
	p, account, e := f.FlutterwavePreview(ctx, tx, u, in.AmountKobo)
	if e != nil {
		return v, account, paymentError(e)
	}
	v.Preview = p
	b, e := json.Marshal(struct {
		Admin, Provider string
		Preview         payinPreview
	}{a.ID, "flutterwave", v})
	if e != nil {
		return v, account, e
	}
	h := sha256.Sum256(b)
	v.ReviewHash = hex.EncodeToString(h[:])
	return v, account, nil
}
func RegisterFlutterwaveRoutes(router chi.Router, f *salarypayments.FlutterwaveFlow, env string, enabled bool) error {
	if f == nil || router == nil || !allowed(f.Pool, env) {
		return ErrInvalid
	}
	return registerFlutterwaveRoutes(router.With(localOnly, workspaceDirect), f, enabled, "")
}
func RegisterHostedFlutterwaveRoutes(router chi.Router, f *salarypayments.FlutterwaveFlow, env, email string, enabled bool) error {
	if f == nil || router == nil || !hostedassessment.Allowed(f.Pool, env) || !ValidEmail(email) {
		return ErrInvalid
	}
	return registerFlutterwaveRoutes(router, f, enabled, email)
}
func registerFlutterwaveRoutes(r chi.Router, f *salarypayments.FlutterwaveFlow, enabled bool, hostedEmail string) error {
	submit := func(execute bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			token, ok := tokenFrom(r)
			if !ok {
				handleError(w, ErrUnauthorized)
				return
			}
			in, e := parsePayin(w, r, execute)
			if e != nil {
				payinError(w, e)
				return
			}
			ctx := r.Context()
			tx, e := f.Pool.Begin(ctx)
			if e != nil {
				handleError(w, e)
				return
			}
			defer rollback(tx)
			a, e := payinActor(ctx, tx, token, enabled)
			if e == nil && hostedEmail != "" && a.Email != hostedEmail {
				e = ErrUnauthorized
			}
			if e != nil {
				payinError(w, e)
				return
			}
			if hostedEmail != "" && in.AmountKobo > 50000000 {
				payinError(w, ErrInvalid)
				return
			}
			var existing uuid.UUID
			var user, review, state string
			var amount int64
			var charge *int64
			e = tx.QueryRow(ctx, `SELECT id,user_id::text,review_hash,state,amount_kobo,charge_id FROM flutterwave_payin_runs WHERE admin_id=$1::text::uuid AND request_id=$2::text::uuid`, a.ID, in.RequestID).Scan(&existing, &user, &review, &state, &amount, &charge)
			if e == nil {
				if !execute || user != in.UserID || review != in.ReviewHash || amount != in.AmountKobo {
					payinError(w, ErrPayinConflict)
					return
				}
				if e = tx.Commit(ctx); e != nil {
					handleError(w, e)
					return
				}
				reply(w, 200, map[string]any{"id": existing, "state": state, "chargeId": charge, "replayed": true, "simulated": true})
				return
			}
			if !errors.Is(e, pgx.ErrNoRows) {
				handleError(w, e)
				return
			}
			v, account, e := flwPreview(f, ctx, tx, a, in)
			if e != nil {
				payinError(w, e)
				return
			}
			if hostedEmail != "" && !strings.HasPrefix(account.Reference, "MockFLWRef-") {
				payinError(w, ErrPayinUnavailable)
				return
			}
			var open bool
			e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM flutterwave_payin_runs WHERE salary_account_id=$1 AND state<>'processed')`, account.ID).Scan(&open)
			if e != nil {
				handleError(w, e)
				return
			}
			if open {
				payinError(w, ErrPayinConflict)
				return
			}
			if !execute {
				if e = audit(ctx, tx, a.ID, "flutterwave_payin_preview", "user", in.UserID); e == nil {
					e = tx.Commit(ctx)
				}
				if e != nil {
					handleError(w, e)
					return
				}
				reply(w, 200, v)
				return
			}
			if v.ReviewHash != in.ReviewHash {
				payinError(w, ErrPayinConflict)
				return
			}
			if hostedEmail != "" {
				if e = salarypayments.CheckHostedReceiptBudget(ctx, tx); e != nil {
					fail(w, 409, "Hosted sandbox receipt budget exhausted or unavailable")
					return
				}
			}
			var run uuid.UUID
			e = tx.QueryRow(ctx, `INSERT INTO flutterwave_payin_runs(admin_id,user_id,salary_account_id,request_id,amount_kobo,review_hash,state) VALUES($1::text::uuid,$2::text::uuid,$3,$4::text::uuid,$5,$6,'requesting') RETURNING id`, a.ID, in.UserID, account.ID, in.RequestID, in.AmountKobo, in.ReviewHash).Scan(&run)
			if e == nil {
				e = audit(ctx, tx, a.ID, "flutterwave_payin_requested", "flutterwave_payin_run", run.String())
			}
			if e == nil {
				e = tx.Commit(ctx)
			}
			if e != nil {
				handleError(w, e)
				return
			}
			// Durable intent exists before the network operation. No retry after uncertain outcome.
			p, providerErr := f.Client.SimulateSalary(ctx, account.Reference, in.AmountKobo)
			finish, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			state = "uncertain"
			charge = nil
			if providerErr == nil {
				state = "awaiting_event"
				charge = &p.ID
			}
			tag, e := f.Pool.Exec(finish, `UPDATE flutterwave_payin_runs SET state=$2,charge_id=$3 WHERE id=$1 AND state='requesting'`, run, state, charge)
			if e != nil || tag.RowsAffected() != 1 {
				fail(w, 503, "Provider result uncertain; inspect existing run. Do not create a new request.")
				return
			}
			reply(w, 202, map[string]any{"id": run, "state": state, "chargeId": charge, "simulated": true, "replayed": false})
		}
	}
	r.Post("/api/admin/flutterwave/payins/preview", submit(false))
	r.Post("/api/admin/flutterwave/payins", submit(true))
	if hostedEmail != "" {
		r.Post("/api/admin/flutterwave/payins/reconcile", hostedPayinReconcile(f, enabled, hostedEmail))
	}
	r.Get("/api/admin/flutterwave/payins/{userID}", func(w http.ResponseWriter, r *http.Request) {
		token, ok := tokenFrom(r)
		if !ok {
			handleError(w, ErrUnauthorized)
			return
		}
		user := chi.URLParam(r, "userID")
		if !validPayinID(user) {
			handleError(w, ErrInvalid)
			return
		}
		ctx := r.Context()
		tx, e := f.Pool.Begin(ctx)
		if e != nil {
			handleError(w, e)
			return
		}
		defer rollback(tx)
		a, e := authenticate(ctx, tx, token)
		if e == nil && hostedEmail != "" && a.Email != hostedEmail {
			e = ErrUnauthorized
		}
		if e != nil {
			handleError(w, e)
			return
		}
		permitted, e := payinPermission(ctx, tx, a)
		if e != nil {
			handleError(w, e)
			return
		}
		eligible := false
		reason := "Sandbox pay-in initiation is disabled"
		if enabled && !permitted {
			reason = "Administrator pay-in permission is required"
		}
		if enabled && permitted {
			uid, parseErr := uuid.Parse(user)
			if parseErr != nil {
				handleError(w, ErrInvalid)
				return
			}
			_, account, previewErr := f.FlutterwavePreview(ctx, tx, uid, 1)
			switch {
			case previewErr != nil:
				switch paymentError(previewErr) {
				case ErrPayinIneligible:
					reason = "Current verified sandbox KYC and active email-verified account required"
				case ErrPayinUnavailable:
					reason = "Provisioned Flutterwave sandbox account or compatible split configuration required"
				default:
					handleError(w, previewErr)
					return
				}
			case hostedEmail != "" && !strings.HasPrefix(account.Reference, "MockFLWRef-"):
				reason = "Provider test-account binding is required"
			default:
				var open bool
				if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM flutterwave_payin_runs WHERE salary_account_id=$1 AND state<>'processed')`, account.ID).Scan(&open); e != nil {
					handleError(w, e)
					return
				}
				if open {
					reason = "A previous provider run is awaiting reconciliation"
				} else {
					eligible = true
					reason = "Ready for a fresh server-side amount review"
				}
			}
		}
		if e = audit(ctx, tx, a.ID, "admin_read", "flutterwave_payin_runs", user); e != nil {
			handleError(w, e)
			return
		}
		rows, e := tx.Query(ctx, `SELECT jsonb_build_object('id',r.id,'state',r.state,'chargeId',r.charge_id,'requestId',r.request_id,'amountKobo',r.amount_kobo,'adminId',r.admin_id,'createdAt',r.created_at,'salaryPaymentId',r.salary_payment_id,'splitExecutionId',r.split_execution_id,'feeKobo',z.fee_kobo,'settledKobo',z.settled_kobo,'confirmedAmountKobo',z.gross_kobo,'providerReference',p.provider_payment_reference,'splitStatus',x.status) FROM flutterwave_payin_runs r LEFT JOIN flutterwave_salary_evidence z ON z.salary_payment_id=r.salary_payment_id LEFT JOIN split_executions x ON x.id=r.split_execution_id LEFT JOIN salary_payments p ON p.id=r.salary_payment_id AND p.user_id=r.user_id WHERE r.user_id=$1::text::uuid ORDER BY r.created_at DESC LIMIT 100`, user)
		if e != nil {
			handleError(w, e)
			return
		}
		items := []json.RawMessage{}
		for rows.Next() {
			var b []byte
			if e = rows.Scan(&b); e != nil {
				break
			}
			items = append(items, json.RawMessage(b))
		}
		rows.Close()
		if e == nil {
			e = rows.Err()
		}
		if e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		reply(w, 200, map[string]any{"items": items, "simulated": true, "enabled": enabled && permitted, "eligible": eligible, "reason": reason})
	})
	return nil
}
