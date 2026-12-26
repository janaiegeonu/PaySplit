BEGIN READ ONLY;
SELECT current_database() AS database, max(version_id) FILTER(WHERE is_applied) AS schema_version FROM goose_db_version;
SELECT event_type, processing_status, count(*) FROM provider_events WHERE provider='flutterwave' AND environment='sandbox' GROUP BY 1,2 ORDER BY 1,2;
SELECT p.id AS payment_id, e.charge_id, e.gross_kobo, e.fee_kobo, e.settled_kobo, x.status AS split_status, x.percentage_basis_kobo, x.eligible_amount_kobo FROM flutterwave_salary_evidence e JOIN salary_payments p ON p.id=e.salary_payment_id LEFT JOIN split_execution_funding f ON f.salary_payment_id=p.id LEFT JOIN split_executions x ON x.id=f.execution_id WHERE p.payment_origin='provider' ORDER BY p.received_at DESC LIMIT 20;
SELECT state,count(*) FROM flutterwave_payouts GROUP BY state ORDER BY state;
SELECT count(*) AS unbalanced_posted_journals FROM (SELECT j.id FROM ledger_journals j LEFT JOIN ledger_entries e ON e.journal_id=j.id WHERE j.status='posted' GROUP BY j.id HAVING count(e.id)<2 OR coalesce(sum(CASE WHEN e.entry_side='debit' THEN e.amount_kobo ELSE -e.amount_kobo END),0)<>0) q;
SELECT count(*) AS duplicate_funding FROM (SELECT salary_payment_id FROM split_execution_funding GROUP BY salary_payment_id HAVING count(*)>1) q;
ROLLBACK;
