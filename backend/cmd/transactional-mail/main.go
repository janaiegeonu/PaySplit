package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/txmail"
)

// Reuse authoritative sandbox notification projection and posted transaction evidence.
// Only the operator's explicitly selected, verified account may receive email.
// Use the same current-state evidence as 16.11A. Monthly summaries cover the
// previous CLOSED calendar month in WAT, never a partial current month.
const candidateCTE = `WITH owner AS (
 SELECT u.id,u.email_verified_at,COALESCE(p.salary_received,false) AS salary_enabled,
 COALESCE(p.wallet_receipts,false) AS wallet_enabled,COALESCE(p.allocation_alerts,false) AS alerts_enabled,
 COALESCE(p.monthly_summary,false) AS monthly_enabled
 FROM users u LEFT JOIN email_notification_preferences p ON p.user_id=u.id
 WHERE u.email=$1 AND u.account_status='active' AND u.email_verified_at IS NOT NULL
), bounds AS (
 SELECT date_trunc('month',now() AT TIME ZONE 'Africa/Lagos') AT TIME ZONE 'Africa/Lagos' AS until_at,
 (date_trunc('month',now() AT TIME ZONE 'Africa/Lagos')-interval '1 month') AT TIME ZONE 'Africa/Lagos' AS from_at
), wallet_evidence AS (
 SELECT u.id, 'wallet:'||a.id::text AS event_key, 'wallet_receipt'::text AS kind, t.status::text AS status,
 t.amount_kobo AS amount,j.posted_at AS occurred_at,t.reference::text AS reference
 FROM owner u JOIN split_allocations a ON a.user_id=u.id
 JOIN local_notification_events n ON n.user_id=u.id AND n.split_execution_id=a.split_execution_id AND n.kind='split_completed'
 JOIN transactions t ON t.id=a.transaction_id AND t.user_id=u.id AND t.split_execution_id=a.split_execution_id
 JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=u.id
 WHERE a.status='successful' AND a.destination_type_snapshot='wallet' AND a.allocated_amount_kobo=t.amount_kobo
 AND t.transaction_type='wallet_allocation' AND t.status='succeeded' AND t.currency_code='NGN'
 AND t.provider IN ('local_sandbox','flutterwave') AND t.provider_environment='sandbox' AND t.completed_at IS NOT NULL
 AND j.status='posted' AND j.journal_type='wallet_allocation' AND j.currency_code='NGN'
), beneficiary_evidence AS (
 SELECT u.id,'beneficiary:'||a.id::text AS event_key,'beneficiary_receipt'::text AS kind,t.status::text AS status,t.amount_kobo AS amount,j.posted_at AS occurred_at,t.reference::text AS reference
 FROM owner u JOIN split_allocations a ON a.user_id=u.id
 JOIN transactions t ON t.id=a.transaction_id AND t.user_id=u.id AND t.split_execution_id=a.split_execution_id
 JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=u.id
 WHERE a.status='successful' AND a.destination_type_snapshot='beneficiary' AND a.allocated_amount_kobo=t.amount_kobo
 AND t.transaction_type='beneficiary_transfer' AND t.status='succeeded' AND t.currency_code='NGN' AND t.provider='flutterwave' AND t.provider_environment='sandbox' AND t.completed_at IS NOT NULL AND j.status='posted' AND j.journal_type='beneficiary_settlement' AND j.currency_code='NGN'
), monthly_events AS (
 SELECT u.id,b.until_at,b.from_at,
 count(*) FILTER (WHERE n.kind='split_completed') AS execution_count,
 count(*) FILTER (WHERE n.kind='allocation_alert') AS alert_count,
 COALESCE(sum(n.amount_kobo) FILTER (WHERE n.kind='salary_received'),0)::bigint AS salary_total
 FROM owner u CROSS JOIN bounds b JOIN local_notification_events n ON n.user_id=u.id
 AND n.occurred_at>=b.from_at AND n.occurred_at<b.until_at
 WHERE $4::boolean AND u.monthly_enabled AND u.email_verified_at<b.until_at
 GROUP BY u.id,b.until_at,b.from_at
), eligible AS (
 SELECT u.id,n.event_id AS event_key,n.kind,n.financial_status AS status,
 COALESCE(n.amount_kobo,0)::bigint AS amount,n.occurred_at,''::text AS reference,
 0::bigint AS salary_total,0::bigint AS execution_count,0::bigint AS alert_count
 FROM owner u JOIN local_notification_events n ON n.user_id=u.id
 WHERE ((n.kind='salary_received' AND u.salary_enabled) OR (n.kind='allocation_alert' AND u.alerts_enabled)) AND n.occurred_at >= $2
 UNION ALL
 SELECT w.*,0::bigint,0::bigint,0::bigint FROM wallet_evidence w JOIN owner u ON u.id=w.id WHERE u.wallet_enabled AND w.occurred_at >= $2
 UNION ALL
 SELECT w.*,0::bigint,0::bigint,0::bigint FROM beneficiary_evidence w WHERE w.occurred_at >= $2
 UNION ALL
 SELECT u.id,'welcome:'||u.id::text,'welcome','verified',0::bigint,u.email_verified_at,''::text,0::bigint,0::bigint,0::bigint
 FROM owner u WHERE u.email_verified_at >= $2
 UNION ALL
 SELECT u.id,'kyc:'||a.id::text||':'||k.status,'verification_result',k.status::text,0::bigint,
 CASE WHEN k.status='approved' THEN k.reviewed_at ELSE k.updated_at END,''::text,0::bigint,0::bigint,0::bigint
 FROM owner u JOIN kyc_cases k ON k.user_id=u.id JOIN kyc_attempts a ON a.id=k.current_attempt_id AND a.user_id=u.id
 WHERE k.provider='bytid' AND a.provider='bytid' AND a.environment='test'
 AND k.status IN ('approved','action_required','rejected')
 AND (CASE WHEN k.status='approved' THEN k.reviewed_at ELSE k.updated_at END) >= $2
 UNION ALL
 SELECT m.id,'monthly:'||to_char(m.from_at AT TIME ZONE 'Africa/Lagos','YYYY-MM'),'monthly_summary','closed',
 (SELECT COALESCE(sum(w.amount),0)::bigint FROM wallet_evidence w WHERE w.id=m.id AND w.occurred_at>=m.from_at AND w.occurred_at<m.until_at),
 m.until_at,to_char(m.from_at AT TIME ZONE 'Africa/Lagos','YYYY-MM'),m.salary_total,m.execution_count,m.alert_count
 FROM monthly_events m WHERE m.until_at >= $2
)
`
const candidates = candidateCTE + `SELECT e.id::text,e.event_key,e.kind,e.status,e.amount,e.occurred_at,e.reference,e.salary_total,e.execution_count,e.alert_count
FROM eligible e WHERE e.occurred_at<=now() AND NOT EXISTS(SELECT 1 FROM transactional_email_deliveries d WHERE d.user_id=e.id AND d.event_key=e.event_key)
ORDER BY e.occurred_at,e.event_key LIMIT $3`

// Claim from the same evidence snapshot, rejecting changed candidate content.
const claim = candidateCTE + `INSERT INTO transactional_email_deliveries(user_id,event_key,kind,state)
SELECT e.id,e.event_key,e.kind,'sending' FROM eligible e WHERE e.id=$5::text::uuid AND e.event_key=$6 AND e.kind=$7 AND e.status=$8
AND e.amount=$9 AND e.occurred_at=$10 AND e.reference=$11 AND e.salary_total=$12 AND e.execution_count=$13 AND e.alert_count=$14 AND e.occurred_at<=now()
AND $3::int BETWEEN 1 AND 50 ON CONFLICT(user_id,event_key) DO NOTHING`

type item struct {
	user  string
	event txmail.Event
}

func localHost(h string) bool {
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "/var/run/postgresql" || h == "/run/postgresql"
}
func cycle(ctx context.Context, c *pgx.Conn, recipient string, since time.Time, limit int, send, monthly bool, smtp txmail.SMTP) error {
	rows, err := c.Query(ctx, candidates, recipient, since, limit, monthly)
	if err != nil {
		return errors.New("cannot read financial notification candidates")
	}
	var items []item
	for rows.Next() {
		var i item
		e := &i.event
		if err = rows.Scan(&i.user, &e.Key, &e.Kind, &e.Status, &e.Amount, &e.OccurredAt, &e.Reference, &e.SalaryTotal, &e.ExecutionCount, &e.AlertCount); err != nil {
			rows.Close()
			return errors.New("invalid candidate record")
		}
		items = append(items, i)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return errors.New("candidate query interrupted")
	}
	if len(items) == 0 {
		if !send {
			fmt.Println("No unclaimed eligible events in this period.")
		}
		return nil
	}
	for _, i := range items {
		e := i.event
		if _, err = txmail.ContentFor(e); err != nil {
			return errors.New("unsupported notification evidence; no claim made for this event")
		}
		if !send {
			fmt.Printf("PREVIEW %s %s\n", e.Kind, e.OccurredAt.UTC().Format(time.RFC3339))
			continue
		}
		message, err := txmail.Message(smtp.From, recipient, e)
		if err != nil {
			return errors.New("message validation failed")
		}
		// Recheck recipient eligibility at claim time. The primary key prevents races
		// between workers. A crash leaves 'sending'; operators must reconcile it.
		tag, err := c.Exec(ctx, claim, recipient, since, limit, monthly, i.user, e.Key, e.Kind, e.Status, e.Amount, e.OccurredAt, e.Reference, e.SalaryTotal, e.ExecutionCount, e.AlertCount)
		if err != nil {
			return errors.New("delivery claim failed; stopping")
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		sendErr := smtp.Send(sendCtx, recipient, message)
		cancel()
		state := "accepted"
		if sendErr != nil {
			state = "uncertain"
		}
		// Attempt to record even if the watch process was interrupted. Never resend
		// automatically if this update fails or SMTP result was uncertain.
		finishCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		tag, err = c.Exec(finishCtx, `UPDATE transactional_email_deliveries SET state=$3,finished_at=now() WHERE user_id=$1::text::uuid AND event_key=$2 AND state='sending'`, i.user, e.Key, state)
		done()
		if err != nil || tag.RowsAffected() != 1 {
			return errors.New("delivery result not recorded; claim requires reconciliation")
		}
		fmt.Printf("%s %s\n", state, e.Kind)
		if sendErr != nil {
			return errors.New("SMTP result uncertain; worker stopped; do not automatically retry")
		}
	}
	return nil
}
func run() error {
	recipient := flag.String("recipient", "", "exact verified email of a consenting sandbox tester")
	cutoff := flag.String("since", "", "earliest event timestamp (RFC3339); keep same value on restarts")
	send := flag.Bool("send", false, "enable SMTP delivery; default preview only")
	watch := flag.Bool("watch", false, "poll every 15 seconds (requires -send)")
	monthly := flag.Bool("monthly-summary", false, "opt in to previous closed month summary for this consenting tester")
	limit := flag.Int("limit", 1, "maximum events per cycle (1-50)")
	flag.Parse()
	if *limit < 1 || *limit > 50 {
		return errors.New("limit must be 1-50")
	}
	if _, e := txmail.Mailbox(*recipient); e != nil {
		return errors.New("provide -recipient with exact registered email")
	}
	since, e := time.Parse(time.RFC3339, *cutoff)
	if e != nil || since.After(time.Now()) {
		return errors.New("provide a valid nonfuture -since timestamp")
	}
	if *watch && !*send {
		return errors.New("-watch requires -send")
	}
	s := txmail.SMTP{Host: os.Getenv("TXMAIL_SMTP_HOST"), Port: os.Getenv("TXMAIL_SMTP_PORT"), Login: os.Getenv("TXMAIL_SMTP_LOGIN"), Password: os.Getenv("TXMAIL_SMTP_KEY"), From: os.Getenv("TXMAIL_FROM")}
	if *send && (os.Getenv("ENABLE_LOCAL_TRANSACTIONAL_EMAIL") != "1" || !s.Valid()) {
		return errors.New("explicit sandbox enable flag and valid TLS SMTP configuration required")
	}
	config, e := pgx.ParseConfig(os.Getenv("DATABASE_URL"))
	if e != nil {
		return errors.New("invalid database configuration")
	}
	if !localHost(config.Host) || (config.Database != "paysplit_dev" && config.Database != "paysplit_test") || (*send && config.Database != "paysplit_dev") {
		return errors.New("local PaySplit database required; sending only on paysplit_dev")
	}
	for _, f := range config.Fallbacks {
		if !localHost(f.Host) {
			return errors.New("nonlocal database fallback prohibited")
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c, e := pgx.ConnectConfig(ctx, config)
	if e != nil {
		return errors.New("database connection failed")
	}
	defer c.Close(context.Background())
	var db string
	if e = c.QueryRow(ctx, "SELECT current_database()").Scan(&db); e != nil || db != config.Database {
		return errors.New("database identity mismatch")
	}
	var allowed bool
	if e = c.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email=$1 AND account_status='active' AND email_verified_at IS NOT NULL)`, *recipient).Scan(&allowed); e != nil || !allowed {
		return errors.New("recipient is not an active verified sandbox account")
	}
	for {
		if e = cycle(ctx, c, *recipient, since, *limit, *send, *monthly, s); e != nil {
			return e
		}
		if !*watch {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(15 * time.Second):
		}
	}
}
func main() {
	if e := run(); e != nil {
		log.Print(e)
		os.Exit(1)
	}
}
