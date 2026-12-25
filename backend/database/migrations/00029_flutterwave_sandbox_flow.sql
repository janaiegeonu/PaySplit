-- +goose Up
-- No existing simulator account is replaced. A provider account has immutable binding data.
CREATE TABLE flutterwave_account_bindings (
 salary_account_id UUID PRIMARY KEY REFERENCES salary_accounts(id) ON DELETE RESTRICT,
 request_reference TEXT NOT NULL UNIQUE,
 provider_order_ref TEXT UNIQUE,
 provider_flw_ref TEXT UNIQUE,
 account_fingerprint CHAR(64) UNIQUE,
 state TEXT NOT NULL CHECK (state IN ('requesting','active','uncertain')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 CHECK (state <> 'active' OR (provider_order_ref IS NOT NULL AND provider_flw_ref IS NOT NULL AND account_fingerprint IS NOT NULL))
);
CREATE TABLE flutterwave_payin_runs (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 admin_id UUID NOT NULL REFERENCES admin_accounts(id) ON DELETE RESTRICT,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 salary_account_id UUID NOT NULL REFERENCES salary_accounts(id) ON DELETE RESTRICT,
 request_id UUID NOT NULL,
 amount_kobo BIGINT NOT NULL CHECK (amount_kobo BETWEEN 1 AND 1000000000),
 review_hash CHAR(64) NOT NULL,
 charge_id BIGINT UNIQUE CHECK(charge_id>0),
 state TEXT NOT NULL CHECK(state IN ('requesting','awaiting_event','uncertain','processed')),
 salary_payment_id UUID UNIQUE REFERENCES salary_payments(id) ON DELETE RESTRICT,
 split_execution_id UUID UNIQUE REFERENCES split_executions(id) ON DELETE RESTRICT,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 UNIQUE(admin_id,request_id)
);
CREATE UNIQUE INDEX flutterwave_one_open_run ON flutterwave_payin_runs(salary_account_id) WHERE state<>'processed';
CREATE TABLE flutterwave_salary_evidence (
 salary_payment_id UUID PRIMARY KEY REFERENCES salary_payments(id) ON DELETE RESTRICT,
 charge_id BIGINT NOT NULL UNIQUE CHECK(charge_id>0),
 gross_kobo BIGINT NOT NULL CHECK(gross_kobo>0),
 fee_kobo BIGINT NOT NULL CHECK(fee_kobo>=0),
 settled_kobo BIGINT NOT NULL CHECK(settled_kobo>0),
 CHECK(gross_kobo=fee_kobo+settled_kobo)
);
CREATE OR REPLACE VIEW local_notification_events AS
WITH receipts AS (
 SELECT p.id,p.user_id,p.amount_kobo,j.posted_at
 FROM salary_payments p
 JOIN transactions t ON t.salary_payment_id=p.id AND t.user_id=p.user_id
 JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=p.user_id
 WHERE p.provider IN ('local_sandbox','flutterwave') AND p.environment='sandbox' AND (p.provider='local_sandbox' OR EXISTS(SELECT 1 FROM flutterwave_salary_evidence z WHERE z.salary_payment_id=p.id AND z.gross_kobo=p.amount_kobo AND z.fee_kobo=t.fee_kobo))
   AND p.payment_origin='admin_sandbox' AND p.status='confirmed'
   AND p.currency_code='NGN' AND t.currency_code=p.currency_code
   AND t.transaction_type='admin_test_payin' AND t.status='succeeded'
   AND t.provider=p.provider AND t.provider_environment=p.environment
   AND t.provider_reference=p.provider_payment_reference AND t.amount_kobo=p.amount_kobo
   AND j.status='posted' AND j.journal_type='salary_receipt' AND j.currency_code=p.currency_code
), completed AS (
 SELECT x.id,x.user_id,x.status,x.completed_at,f.salary_payment_id
 FROM split_executions x JOIN split_execution_funding f ON f.execution_id=x.id AND f.user_id=x.user_id JOIN receipts r ON r.id=f.salary_payment_id AND r.user_id=x.user_id
 WHERE x.execution_type IN ('automatic','manual') AND x.status IN ('successful','partially_completed','failed')
   AND x.completed_at IS NOT NULL
)
SELECT 'salary:'||r.id::text AS event_id,r.user_id,'salary_received'::text AS kind,
 'Synthetic salary received'::text AS title,'A confirmed sandbox salary receipt was posted; review gross amount, fees and net balance.'::text AS message,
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
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM flutterwave_account_bindings) OR EXISTS(SELECT 1 FROM flutterwave_payin_runs) OR EXISTS(SELECT 1 FROM flutterwave_salary_evidence) THEN
 RAISE EXCEPTION 'Flutterwave records exist; rollback would destroy financial history'; END IF;
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW local_notification_events AS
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
 SELECT x.id,x.user_id,x.status,x.completed_at,f.salary_payment_id
 FROM split_executions x JOIN split_execution_funding f ON f.execution_id=x.id AND f.user_id=x.user_id JOIN receipts r ON r.id=f.salary_payment_id AND r.user_id=x.user_id
 WHERE x.execution_type IN ('automatic','manual') AND x.status IN ('successful','partially_completed','failed')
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


DROP TABLE flutterwave_salary_evidence;
DROP TABLE flutterwave_payin_runs;
DROP TABLE flutterwave_account_bindings;
