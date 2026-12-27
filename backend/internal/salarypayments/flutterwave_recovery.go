package salarypayments

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"log"
	"time"
)

// FlutterwaveRunError exposes a fixed stage label, never provider or SQL text.
type FlutterwaveRunError struct {
	Stage string
	Err   error
}

func (e *FlutterwaveRunError) Error() string { return "payment reconciliation blocked at " + e.Stage }
func (e *FlutterwaveRunError) Unwrap() error { return e.Err }

// Claim one existing sandbox intent after allowing time for the real webhook.
// The durable audit lease bounds provider calls across restarts and replicas.
// No new charge is ever submitted. The existing owner/run locks and unique
// evidence constraints remain responsible for exactly-once ledger posting.
func (f *FlutterwaveFlow) reconcileRecordedBatch(ctx context.Context) {
	if !f.hostedAssessment || !f.AllowIncoming {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	tx, err := f.Pool.Begin(ctx)
	if err != nil {
		return
	}
	defer rollback(tx)
	var run uuid.UUID
	var charge int64
	err = tx.QueryRow(ctx, `SELECT r.id,r.charge_id FROM flutterwave_payin_runs r
 WHERE r.state='awaiting_event' AND r.charge_id>0 AND r.created_at<NOW()-interval '45 seconds'
 AND NOT EXISTS (SELECT 1 FROM audit_logs l WHERE l.entity_type='flutterwave_payin_run' AND l.entity_id=r.id AND l.action IN ('flutterwave_recovery_attempt','flutterwave_reconcile_requested') AND l.created_at>NOW()-interval '2 minutes')
 AND (SELECT count(*) FROM audit_logs l WHERE l.entity_type='flutterwave_payin_run' AND l.entity_id=r.id AND l.action='flutterwave_recovery_attempt') < 10
 ORDER BY r.created_at,r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`).Scan(&run, &charge)
	if errors.Is(err, pgx.ErrNoRows) {
		return
	}
	if err != nil {
		log.Printf("Flutterwave recovery claim failed: sqlstate=%s", flutterwaveSQLState(err))
		return
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','flutterwave_recovery_attempt','flutterwave_payin_run',$1,jsonb_build_object('chargeId',$2::bigint))`, run, charge)
	if err != nil {
		return
	}
	if err = tx.Commit(ctx); err != nil {
		return
	}
	if err = f.processVerifiedRun(ctx, run, charge, uuid.Nil, true); err != nil {
		log.Printf("Flutterwave automatic recovery deferred: run=%s stage_error=%T", run, err)
	}
}
