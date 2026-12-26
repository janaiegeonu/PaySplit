package txmail

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
)

type HostedHTMLSender interface {
	SendTransactionalHTML(context.Context, string, string, string) error
}
type HostedWorker struct {
	pool       *pgxpool.Pool
	sender     HostedHTMLSender
	recipients []string
	since      time.Time
}
type hostedItem struct {
	user  string
	event Event
}

func NewHostedWorker(pool *pgxpool.Pool, env string, sender HostedHTMLSender, recipients []string, since time.Time) (*HostedWorker, error) {
	if !hostedassessment.Allowed(pool, env) || sender == nil || len(recipients) < 1 || len(recipients) > 10 || since.IsZero() || since.After(time.Now()) {
		return nil, errors.New("hosted transactional worker configuration refused")
	}
	for _, r := range recipients {
		if _, err := Mailbox(r); err != nil {
			return nil, errors.New("invalid recipient")
		}
	}
	return &HostedWorker{pool, sender, append([]string(nil), recipients...), since}, nil
}

func (w *HostedWorker) Run(ctx context.Context) {
	timer := time.NewTicker(30 * time.Second)
	defer timer.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := w.cycle(ctx); err != nil && ctx.Err() == nil {
			log.Print("Hosted transactional email cycle deferred; inspect delivery state")
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
func (w *HostedWorker) cycle(ctx context.Context) error {
	for _, recipient := range w.recipients {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		rows, err := w.pool.Query(qctx, hostedCandidates, recipient, w.since, hostedBatchLimit, true)
		if err != nil {
			cancel()
			return err
		}
		var items []hostedItem
		for rows.Next() {
			var i hostedItem
			e := &i.event
			err = rows.Scan(&i.user, &e.Key, &e.Kind, &e.Status, &e.Amount, &e.OccurredAt, &e.Reference, &e.SalaryTotal, &e.ExecutionCount, &e.AlertCount)
			if err != nil {
				break
			}
			items = append(items, i)
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		cancel()
		if err != nil {
			return err
		}
		for _, i := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			subject, html, err := HostedContent(i.event)
			if err != nil {
				log.Print("Hosted email evidence unsupported; not claimed")
				continue
			}
			claimed, budget, err := w.claim(ctx, recipient, i)
			if err != nil {
				return err
			}
			if !budget {
				return nil
			}
			if !claimed {
				continue
			}
			sctx, done := context.WithTimeout(ctx, 15*time.Second)
			err = w.sender.SendTransactionalHTML(sctx, recipient, subject, html)
			done()
			state := "accepted"
			if err != nil {
				state = "uncertain"
			}
			// Once claimed, never send the same event again automatically, even on crash.
			fctx, finish := context.WithTimeout(context.Background(), 5*time.Second)
			tag, ferr := w.pool.Exec(fctx, `UPDATE transactional_email_deliveries SET state=$3,finished_at=now() WHERE user_id=$1::text::uuid AND event_key=$2 AND state='sending'`, i.user, i.event.Key, state)
			finish()
			if ferr != nil || tag.RowsAffected() != 1 {
				return errors.New("hosted email claim needs reconciliation")
			}
			log.Printf("Hosted transactional email %s kind=%s", state, i.event.Kind)
			if err != nil {
				return errors.New("hosted email provider result uncertain")
			}
		}
	}
	return nil
}
func (w *HostedWorker) claim(ctx context.Context, recipient string, i hostedItem) (bool, bool, error) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := w.pool.BeginTx(cctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback(context.Background())
	// Serializes persistent daily claim budget across Render instances. Includes
	// uncertain and in-progress deliveries, so restarts do not reset the quota.
	if _, err = tx.Exec(cctx, `SELECT pg_advisory_xact_lock(427531601435)`); err != nil {
		return false, false, err
	}
	var used int
	if err = tx.QueryRow(cctx, `SELECT count(*) FROM transactional_email_deliveries WHERE claimed_at>now()-interval '24 hours'`).Scan(&used); err != nil {
		return false, false, err
	}
	if used >= hostedDailyCap {
		return false, false, nil
	}
	e := i.event
	tag, err := tx.Exec(cctx, hostedClaim, recipient, w.since, hostedBatchLimit, true, i.user, e.Key, e.Kind, e.Status, e.Amount, e.OccurredAt, e.Reference, e.SalaryTotal, e.ExecutionCount, e.AlertCount)
	if err != nil {
		return false, false, err
	}
	if err = tx.Commit(cctx); err != nil {
		return false, false, err
	}
	return tag.RowsAffected() == 1, true, nil
}
