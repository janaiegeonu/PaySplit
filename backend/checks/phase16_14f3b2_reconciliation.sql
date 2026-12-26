-- Read-only operator review. Never retry a provider submission or email from this report.
BEGIN READ ONLY;
SELECT current_database() AS database, max(version_id) FILTER(WHERE is_applied) AS schema_version FROM goose_db_version;
SELECT event_type,processing_status,count(*) AS events,min(received_at) AS oldest FROM provider_events WHERE provider='flutterwave' AND environment='sandbox' GROUP BY 1,2 ORDER BY 1,2;
SELECT state,count(*) AS payouts FROM flutterwave_payouts GROUP BY 1 ORDER BY 1;
SELECT p.id,p.reference,p.provider_id,p.state,p.retry_at,t.status AS transaction_status FROM flutterwave_payouts p JOIN transactions t ON t.id=p.transaction_id WHERE p.state IN ('submitting','uncertain','submitted','queued') ORDER BY p.retry_at LIMIT 50;
SELECT kind,state,count(*) AS emails,min(claimed_at) AS oldest FROM transactional_email_deliveries GROUP BY 1,2 ORDER BY 1,2;
SELECT user_id,event_key,kind,state,claimed_at FROM transactional_email_deliveries WHERE state IN ('uncertain','sending') ORDER BY claimed_at LIMIT 50;
SELECT count(*) AS unbalanced_posted_journals FROM (SELECT j.id FROM ledger_journals j LEFT JOIN ledger_entries e ON e.journal_id=j.id WHERE j.status='posted' GROUP BY j.id HAVING count(e.id)<2 OR coalesce(sum(CASE WHEN e.entry_side='debit' THEN e.amount_kobo ELSE -e.amount_kobo END),0)<>0) q;
SELECT count(*) AS duplicate_funding FROM (SELECT salary_payment_id FROM split_execution_funding GROUP BY salary_payment_id HAVING count(*)>1) q;
SELECT count(*) AS untouched_confirmed_provider_receipts FROM salary_payments p WHERE p.provider='flutterwave' AND p.environment='sandbox' AND p.status='confirmed' AND NOT EXISTS(SELECT 1 FROM split_execution_funding f WHERE f.salary_payment_id=p.id) AND NOT EXISTS(SELECT 1 FROM split_executions x WHERE x.salary_payment_id=p.id);
ROLLBACK;
