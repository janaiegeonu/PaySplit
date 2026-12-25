-- +goose Up
CREATE TABLE notification_preferences (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,
    salary_received BOOLEAN NOT NULL DEFAULT TRUE,
    split_completed BOOLEAN NOT NULL DEFAULT TRUE,
    allocation_alerts BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE notification_reads (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    event_id TEXT NOT NULL CHECK (event_id ~ '^(salary|split|allocation):[0-9a-f-]{36}$'),
    read_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id,event_id)
);
-- Read-only projection: no notification writes in the financial transaction.
-- Stable event keys deduplicate replays; events reflect current financial state.
CREATE VIEW local_notification_events AS
WITH receipts AS (
 SELECT p.id,p.user_id,p.amount_kobo,j.posted_at
 FROM salary_payments p
 JOIN transactions t ON t.salary_payment_id=p.id AND t.user_id=p.user_id
 JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=p.user_id
 WHERE p.provider='local_sandbox' AND p.environment='sandbox'
   AND p.payment_origin='admin_sandbox' AND p.status='confirmed'
   AND p.currency_code='NGN' AND t.currency_code=p.currency_code
   AND t.transaction_type='admin_test_payin' AND t.status='succeeded'
   AND t.provider=p.provider AND t.provider_environment=p.environment
   AND t.provider_reference=p.provider_payment_reference AND t.amount_kobo=p.amount_kobo
   AND j.status='posted' AND j.journal_type='salary_receipt' AND j.currency_code=p.currency_code
), completed AS (
 SELECT x.id,x.user_id,x.status,x.completed_at,x.salary_payment_id
 FROM split_executions x JOIN receipts r ON r.id=x.salary_payment_id AND r.user_id=x.user_id
 WHERE x.execution_type='automatic' AND x.status IN ('successful','partially_completed','failed')
   AND x.completed_at IS NOT NULL
)
SELECT 'salary:'||r.id::text AS event_id,r.user_id,'salary_received'::text AS kind,
 'Synthetic salary received'::text AS title,'A local synthetic salary receipt was posted.'::text AS message,
 r.amount_kobo,r.posted_at AS occurred_at,r.id AS salary_payment_id,NULL::uuid AS split_execution_id,
 NULL::uuid AS allocation_id,'confirmed'::text AS financial_status
FROM receipts r
UNION ALL
SELECT 'split:'||x.id::text,x.user_id,'split_completed', 'Synthetic salary split evaluated',
 CASE x.status WHEN 'successful' THEN 'Salary split evaluation completed. Review the allocation details.'
 WHEN 'partially_completed' THEN 'Some allocations were unsuccessful. Review the split details.'
 ELSE 'No allocation succeeded. Review the split details.' END,
 NULL::bigint,x.completed_at,x.salary_payment_id,x.id,NULL::uuid,x.status::text
FROM completed x
UNION ALL
SELECT 'allocation:'||a.id::text,a.user_id,'allocation_alert', 'Synthetic allocation unsuccessful',
 CASE a.status WHEN 'skipped_insufficient_funds' THEN 'An allocation was skipped due to insufficient funds.'
 ELSE 'An allocation failed. Review the split details.' END,
 a.requested_amount_kobo,x.completed_at,x.salary_payment_id,x.id,a.id,a.status::text
FROM split_allocations a JOIN completed x ON x.id=a.split_execution_id AND x.user_id=a.user_id
WHERE a.status IN ('failed','skipped_insufficient_funds');

-- +goose Down
DROP VIEW local_notification_events;
DROP TABLE notification_reads;
DROP TABLE notification_preferences;
