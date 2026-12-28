-- Run privately in Neon SQL Editor, never in a migration. No writes.
BEGIN READ ONLY;
SELECT current_database() AS database;
SELECT count(*) AS unbalanced_posted_journals FROM (
 SELECT j.id FROM ledger_journals j LEFT JOIN ledger_entries e ON e.journal_id=j.id
 WHERE j.status='posted' GROUP BY j.id
 HAVING count(e.id)<2 OR coalesce(sum(CASE WHEN e.entry_side='debit' THEN e.amount_kobo ELSE -e.amount_kobo END),0)<>0
) q;
SELECT count(*) AS duplicate_funding FROM (SELECT salary_payment_id FROM split_execution_funding GROUP BY salary_payment_id HAVING count(*)>1) q;
SELECT count(*) AS duplicate_provider_charge FROM (SELECT charge_id FROM flutterwave_salary_evidence GROUP BY charge_id HAVING count(*)>1) q;
SELECT r.state,r.charge_id,r.amount_kobo/100.0 AS submitted_naira,
 r.salary_payment_id IS NOT NULL AS receipt_linked,r.split_execution_id IS NOT NULL AS split_linked,
 e.gross_kobo/100.0 AS gross_naira,e.fee_kobo/100.0 AS fee_naira,e.settled_kobo/100.0 AS net_naira
 FROM flutterwave_payin_runs r LEFT JOIN flutterwave_salary_evidence e ON e.salary_payment_id=r.salary_payment_id
 WHERE r.charge_id=10695477;
SELECT event_type,signature_verified,processing_status,count(*) AS events FROM provider_events
 WHERE provider='flutterwave' AND environment='sandbox' GROUP BY 1,2,3 ORDER BY 1,2,3;
ROLLBACK;
