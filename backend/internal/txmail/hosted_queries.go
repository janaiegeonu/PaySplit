package txmail

// Reuse the original authoritative event projection and claim predicate.
const hostedCandidateCTE = `WITH owner AS (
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
 AND t.provider='flutterwave' AND t.provider_environment='sandbox' AND t.completed_at IS NOT NULL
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
const hostedCandidates = hostedCandidateCTE + `SELECT e.id::text,e.event_key,e.kind,e.status,e.amount,e.occurred_at,e.reference,e.salary_total,e.execution_count,e.alert_count
FROM eligible e WHERE e.occurred_at<=now() AND NOT EXISTS(SELECT 1 FROM transactional_email_deliveries d WHERE d.user_id=e.id AND d.event_key=e.event_key)
ORDER BY e.occurred_at,e.event_key LIMIT $3`

// Claim from the same evidence snapshot, rejecting changed candidate content.
const hostedClaim = hostedCandidateCTE + `INSERT INTO transactional_email_deliveries(user_id,event_key,kind,state)
SELECT e.id,e.event_key,e.kind,'sending' FROM eligible e WHERE e.id=$5::text::uuid AND e.event_key=$6 AND e.kind=$7 AND e.status=$8
AND e.amount=$9 AND e.occurred_at=$10 AND e.reference=$11 AND e.salary_total=$12 AND e.execution_count=$13 AND e.alert_count=$14 AND e.occurred_at<=now()
AND $3::int BETWEEN 1 AND 50 ON CONFLICT(user_id,event_key) DO NOTHING`
