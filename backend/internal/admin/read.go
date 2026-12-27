package admin

import (
	"context"
	"github.com/jackc/pgx/v5"
)

// Every selected field is explicit. Never serialize database rows, encrypted
// account numbers, KYC evidence, provider payloads, or password/session hashes.
const userProjection = `jsonb_build_object('id',u.id,'publicId',u.public_id,'firstName',u.first_name,'lastName',u.last_name,'email',u.email,'emailVerified',u.email_verified_at IS NOT NULL,'accountStatus',u.account_status,'kycStatus',COALESCE(k.status,'not_started'),'salaryAccountStatus',COALESCE(s.status,'not_provisioned'),'salaryProvider',s.provider,'salaryEnvironment',s.environment,'salaryBankName',s.bank_name,'salaryMaskedAccountNumber',CASE WHEN s.account_number_last4 IS NOT NULL THEN '******'||s.account_number_last4::text END,'createdAt',u.created_at,'payinEnabled',false,'payinEligibilityChecked',false,'payinCapabilityEndpoint','/api/admin/payin-capability')`
const userJoin = ` FROM users u LEFT JOIN kyc_cases k ON k.user_id=u.id LEFT JOIN salary_accounts s ON s.user_id=u.id `
const paymentProjection = `jsonb_build_object('id',p.id,'userId',p.user_id,'publicId',u.public_id,'reference',p.provider_payment_reference,'provider',p.provider,'environment',p.environment,'origin',p.payment_origin,'amountKobo',p.amount_kobo,'feeKobo',COALESCE(z.fee_kobo,0),'settledKobo',COALESCE(z.settled_kobo,p.amount_kobo),'currency',p.currency_code,'status',p.status,'receivedAt',p.received_at,'confirmedAt',p.confirmed_at,'simulated',p.provider IN ('local_sandbox','flutterwave') AND p.environment='sandbox','splitExecutionId',e.id,'splitStatus',e.status)`
const paymentJoin = ` FROM salary_payments p JOIN users u ON u.id=p.user_id LEFT JOIN split_execution_funding f ON f.salary_payment_id=p.id AND f.user_id=p.user_id LEFT JOIN split_executions e ON e.id=f.execution_id AND e.user_id=p.user_id LEFT JOIN flutterwave_salary_evidence z ON z.salary_payment_id=p.id `

func readResource(ctx context.Context, tx pgx.Tx, a Identity, q Query) (any, error) {
	n, o := q.Limit+1, q.Offset
	switch q.Resource {
	case "me":
		return a, nil
	case "overview":
		return oneJSON(ctx, tx, `SELECT jsonb_build_object('totalUsers',count(*),'kycApprovedUsers',count(*) FILTER(WHERE k.status='approved'),'kycNotApprovedUsers',count(*) FILTER(WHERE k.status IS DISTINCT FROM 'approved'),'emailVerifiedUsers',count(*) FILTER(WHERE u.email_verified_at IS NOT NULL),'provisionedSalaryAccounts',count(*) FILTER(WHERE s.status='provisioned'),'confirmedSyntheticSalaryKobo',(SELECT COALESCE(sum(p.amount_kobo),0)::text FROM salary_payments p WHERE p.provider IN ('local_sandbox','flutterwave') AND p.environment='sandbox' AND (p.payment_origin='admin_sandbox' OR (p.provider='flutterwave' AND p.payment_origin='provider')) AND p.currency_code='NGN' AND p.status='confirmed' AND p.confirmed_at IS NOT NULL AND EXISTS(SELECT 1 FROM transactions t JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=t.user_id WHERE t.salary_payment_id=p.id AND t.user_id=p.user_id AND t.status='succeeded' AND ((p.payment_origin='admin_sandbox' AND t.transaction_type='admin_test_payin') OR (p.provider='flutterwave' AND p.payment_origin='provider' AND t.transaction_type='salary_credit')) AND t.amount_kobo=p.amount_kobo AND t.currency_code=p.currency_code AND t.provider=p.provider AND t.provider_environment=p.environment AND j.status='posted' AND j.journal_type='salary_receipt')),'currency','NGN','payinEnabled',false,'payinEligibilityChecked',false,'payinCapabilityEndpoint','/api/admin/payin-capability','scope',CASE WHEN current_database()='paysplit_assessment' THEN 'hosted_admin_observer' ELSE 'local_admin_observer' END)`+userJoin)
	case "users":
		return pageJSON(ctx, tx, q, `SELECT `+userProjection+userJoin+` WHERE $1::text='' OR strpos(lower(u.email||' '||u.first_name||' '||u.last_name||' '||u.public_id),lower($1::text))>0 ORDER BY u.created_at DESC,u.id DESC LIMIT $2 OFFSET $3`, q.Search, n, o)
	case "user":
		return oneJSON(ctx, tx, `SELECT `+userProjection+userJoin+` WHERE u.id=$1::text::uuid`, q.ID)
	case "salary-payments":
		return pageJSON(ctx, tx, q, `SELECT `+paymentProjection+paymentJoin+` WHERE (NULLIF($1::text,'') IS NULL OR p.user_id=NULLIF($1::text,'')::uuid) ORDER BY p.received_at DESC,p.id DESC LIMIT $2 OFFSET $3`, q.UserID, n, o)
	case "salary-payment":
		return oneJSON(ctx, tx, `SELECT `+paymentProjection+paymentJoin+` WHERE p.id=$1::text::uuid`, q.ID)
	case "audit":
		return pageJSON(ctx, tx, q, `SELECT jsonb_build_object('id',id,'actorId',actor_id,'action',action,'entityType',entity_type,'entityId',entity_id,'createdAt',created_at) FROM audit_logs WHERE actor_type='admin' OR (actor_type='system' AND action IN ('local_admin_created','local_admin_payin_permission_changed','hosted_admin_created')) ORDER BY created_at DESC,id DESC LIMIT $1 OFFSET $2`, n, o)
	case "allocations":
		var exists bool
		if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM split_executions WHERE id=$1::text::uuid)`, q.ID).Scan(&exists); e != nil {
			return nil, e
		}
		if !exists {
			return nil, ErrNotFound
		}
		return pageJSON(ctx, tx, q, `SELECT jsonb_build_object('id',id,'ruleName',rule_name_snapshot,'destinationType',destination_type_snapshot,'destinationName',destination_name_snapshot,'priority',priority_snapshot,'executionOrder',execution_order,'requestedAmountKobo',requested_amount_kobo,'allocatedAmountKobo',allocated_amount_kobo,'availableBeforeKobo',available_before_kobo,'status',status,'failureReason',CASE WHEN status='skipped_insufficient_funds' THEN 'Insufficient funds' WHEN status='failed' THEN 'Allocation unsuccessful; see recorded status' END,'transactionId',transaction_id,'feeReservedKobo',COALESCE((SELECT fee_cap_kobo FROM flutterwave_payouts WHERE allocation_id=split_allocations.id),0),'feePaidKobo',COALESCE((SELECT actual_fee_kobo FROM flutterwave_payouts WHERE allocation_id=split_allocations.id),0),'payoutState',(SELECT state FROM flutterwave_payouts WHERE allocation_id=split_allocations.id)) FROM split_allocations WHERE split_execution_id=$1::text::uuid ORDER BY execution_order NULLS LAST,priority_snapshot,id LIMIT $2 OFFSET $3`, q.ID, n, o)
	}
	var exists bool
	if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1::text::uuid)`, q.ID).Scan(&exists); e != nil {
		return nil, e
	}
	if !exists {
		return nil, ErrNotFound
	}
	var sql string
	switch q.Resource {
	case "wallets":
		sql = `SELECT jsonb_build_object('id',w.id,'name',w.name,'category',w.category,'status',w.status,'targetAmountKobo',w.target_amount_kobo,'linkedRuleId',r.id,'linkedRuleStatus',r.status) FROM wallets w LEFT JOIN split_rules r ON r.wallet_id=w.id AND r.user_id=w.user_id AND r.status<>'deleted' WHERE w.user_id=$1::text::uuid ORDER BY w.created_at DESC,w.id DESC LIMIT $2 OFFSET $3`
	case "beneficiaries":
		sql = `SELECT jsonb_build_object('id',b.id,'name',b.name,'category',b.category,'status',b.status,'bankName',b.bank_name,'maskedAccountNumber','******'||b.account_number_last4::text,'lookupEnvironment',b.lookup_environment,'lookupProvider',b.lookup_provider,'linkedRuleId',r.id,'linkedRuleStatus',r.status) FROM beneficiaries b LEFT JOIN split_rules r ON r.beneficiary_id=b.id AND r.user_id=b.user_id AND r.status<>'deleted' WHERE b.user_id=$1::text::uuid ORDER BY b.created_at DESC,b.id DESC LIMIT $2 OFFSET $3`
	case "split-rules":
		sql = `SELECT jsonb_build_object('id',r.id,'name',r.name,'destinationType',r.destination_type,'destinationId',COALESCE(r.wallet_id,r.beneficiary_id),'destinationName',COALESCE(w.name,b.name),'allocationType',r.allocation_type,'fixedAmountKobo',r.fixed_amount_kobo,'percentageBasisPoints',r.percentage_basis_points,'priority',r.priority,'status',r.status,'createdAt',r.created_at) FROM split_rules r LEFT JOIN wallets w ON w.id=r.wallet_id AND w.user_id=r.user_id LEFT JOIN beneficiaries b ON b.id=r.beneficiary_id AND b.user_id=r.user_id WHERE r.user_id=$1::text::uuid ORDER BY r.priority,r.created_sequence LIMIT $2 OFFSET $3`
	case "transactions":
		sql = `SELECT jsonb_build_object('id',t.id,'reference',t.reference,'transactionType',t.transaction_type,'status',t.status,'amountKobo',t.amount_kobo,'feeKobo',t.fee_kobo,'currency',t.currency_code,'provider',t.provider,'providerEnvironment',t.provider_environment,'salaryPaymentId',t.salary_payment_id,'splitExecutionId',t.split_execution_id,'journalStatus',j.status,'createdAt',t.created_at) FROM transactions t LEFT JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=t.user_id WHERE t.user_id=$1::text::uuid ORDER BY t.created_at DESC,t.id DESC LIMIT $2 OFFSET $3`
	case "split-executions":
		sql = `SELECT jsonb_build_object('id',e.id,'salaryPaymentId',e.salary_payment_id,'status',e.status,'executionType',e.execution_type,'eligibleAmountKobo',e.eligible_amount_kobo,'percentageBasisKobo',e.percentage_basis_kobo,'completedAt',e.completed_at,'createdAt',e.created_at) FROM split_executions e WHERE e.user_id=$1::text::uuid ORDER BY e.created_at DESC,e.id DESC LIMIT $2 OFFSET $3`
	default:
		return nil, ErrInvalid
	}
	return pageJSON(ctx, tx, q, sql, q.ID, n, o)
}
