package admin

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"io"
	"log"
	"mime"
	"net/http"
)

type reconcileInput struct {
	RunID   string `json:"runId"`
	Confirm bool   `json:"confirm"`
}

func parseReconcile(w http.ResponseWriter, r *http.Request) (reconcileInput, error) {
	var in reconcileInput
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" || r.URL.RawQuery != "" {
		return in, ErrInvalid
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || !validPayinID(in.RunID) || !in.Confirm {
		return in, ErrInvalid
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return in, ErrInvalid
	}
	return in, nil
}
func hostedPayinReconcile(f *salarypayments.FlutterwaveFlow, enabled bool, email string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := tokenFrom(r)
		if !ok {
			handleError(w, ErrUnauthorized)
			return
		}
		in, e := parseReconcile(w, r)
		if e != nil {
			handleError(w, e)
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
		if e == nil && a.Email != email {
			e = ErrUnauthorized
		}
		if e != nil {
			payinError(w, e)
			return
		}
		var state string
		var charge int64
		e = tx.QueryRow(ctx, `SELECT state,COALESCE(charge_id,0) FROM flutterwave_payin_runs WHERE id=$1::uuid AND admin_id=$2::uuid FOR UPDATE`, in.RunID, a.ID).Scan(&state, &charge)
		if errors.Is(e, pgx.ErrNoRows) {
			fail(w, 404, "Recorded pay-in run not found")
			return
		}
		if e != nil {
			handleError(w, e)
			return
		}
		if state == "processed" {
			reply(w, 200, map[string]any{"state": "processed", "replayed": true})
			return
		}
		if state != "awaiting_event" || charge <= 0 {
			fail(w, 409, "Run has no confirmed provider charge ID; investigate before retrying")
			return
		}
		var recent bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM audit_logs WHERE actor_type='admin' AND actor_id=$1::uuid AND entity_id=$2::uuid AND action='flutterwave_reconcile_requested' AND created_at>NOW()-interval '30 seconds')`, a.ID, in.RunID).Scan(&recent)
		if e != nil {
			handleError(w, e)
			return
		}
		if recent {
			fail(w, 429, "Reconciliation recently requested; refresh or retry after 30 seconds")
			return
		}
		if e = audit(ctx, tx, a.ID, "flutterwave_reconcile_requested", "flutterwave_payin_run", in.RunID); e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			handleError(w, e)
			return
		}
		run, _ := uuid.Parse(in.RunID)
		actor, _ := uuid.Parse(a.ID)
		if e = f.ReconcileHostedRun(ctx, run, actor); e != nil {
			log.Printf("Flutterwave reconciliation deferred: run=%s error_type=%T", run, e)
			var blocked *salarypayments.FlutterwaveRunError
			if errors.As(e, &blocked) {
				fail(w, 409, "Payment remains unresolved at stage: "+blocked.Stage+". Do not send another payment.")
			} else {
				fail(w, 409, "Payment remains unresolved before verification. Do not send another payment.")
			}
			return
		}
		reply(w, 200, map[string]any{"state": "processed", "replayed": false})
	}
}
