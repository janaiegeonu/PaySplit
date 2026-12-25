package salarypayments

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
)

// RunSyntheticSplit is an operator-only continuation of a confirmed local pay-in.
// Never register it as a customer HTTP mutation. All writes commit together.
func RunSyntheticSplit(ctx context.Context, pool *pgxpool.Pool, env string, user, payment uuid.UUID) (SplitResult, error) {
	if pool == nil || !AllowedEnvironment(env) || !AllowedDatabase(pool.Config().ConnConfig.Host, pool.Config().ConnConfig.Database) {
		return SplitResult{}, ErrUnsafeEnvironment
	}
	for _, f := range pool.Config().ConnConfig.Fallbacks {
		if !AllowedDatabase(f.Host, pool.Config().ConnConfig.Database) {
			return SplitResult{}, ErrUnsafeEnvironment
		}
	}
	tx, e := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if e != nil {
		return SplitResult{}, e
	}
	defer rollback(tx)
	result, e := splitInTx(ctx, tx, user, payment)
	if e != nil {
		return SplitResult{}, e
	}
	if e = tx.Commit(ctx); e != nil {
		return SplitResult{}, fmt.Errorf("split commit uncertain; retry SAME salary receipt: %w", e)
	}
	return result, nil
}

func splitInTx(ctx context.Context, tx pgx.Tx, user, payment uuid.UUID) (SplitResult, error) {
	return splitInTxSource(ctx, tx, user, payment, "local_operator_cli")
}

func splitInTxSource(ctx context.Context, tx pgx.Tx, user, payment uuid.UUID, source string) (SplitResult, error) {
	if user == uuid.Nil || payment == uuid.Nil {
		return SplitResult{}, ErrInvalid
	}
	var db string
	if e := tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil {
		return SplitResult{}, e
	}
	if db != "paysplit_dev" && db != "paysplit_test" {
		return SplitResult{}, ErrUnsafeEnvironment
	}
	// Same owner -> KYC -> salary account lock order as Phase 11 and rule activation.
	if e := kyc.RequireSandboxFinancialEligibility(ctx, tx, user, "test"); e != nil {
		return SplitResult{}, e
	}
	var salary, balance uuid.UUID
	e := tx.QueryRow(ctx, `SELECT id FROM salary_accounts WHERE user_id=$1 AND provider='local_sandbox' AND environment='test' AND status='provisioned' AND currency_code='NGN' AND bank_code='SIMULATOR' AND provider_account_id='local-salary-'||id::text AND provisioned_at IS NOT NULL AND octet_length(account_number_ciphertext)>0 FOR UPDATE`, user).Scan(&salary)
	if e != nil {
		return SplitResult{}, e
	}
	var amount int64
	e = tx.QueryRow(ctx, `SELECT amount_kobo FROM salary_payments WHERE id=$1 AND user_id=$2 AND salary_account_id=$3 AND provider='local_sandbox' AND environment='sandbox' AND payment_origin='admin_sandbox' AND status='confirmed' AND confirmed_at IS NOT NULL AND currency_code='NGN' FOR UPDATE`, payment, user, salary).Scan(&amount)
	if e != nil {
		return SplitResult{}, e
	}
	receipt, e := readReceipt(ctx, tx, user, payment)
	if e != nil {
		return SplitResult{}, e
	}
	if receipt.AmountKobo != amount || Validate(receipt.Reference, amount) != nil {
		return SplitResult{}, ErrSplitState
	}
	var existing uuid.UUID
	e = tx.QueryRow(ctx, `SELECT x.id FROM split_executions x JOIN split_execution_funding f ON f.execution_id=x.id AND f.user_id=x.user_id WHERE f.salary_payment_id=$1 AND x.user_id=$2`, payment, user).Scan(&existing)
	if e == nil {
		v, e := readSplit(ctx, tx, user, existing)
		if e != nil {
			return SplitResult{}, e
		}
		v.Replayed = true
		return v, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return SplitResult{}, e
	}
	e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE salary_account_id=$1 AND user_id=$2 AND account_role='salary_balance' AND status='active' AND currency_code='NGN' AND account_type='liability' AND normal_side='credit' FOR UPDATE`, salary, user).Scan(&balance)
	if e != nil {
		return SplitResult{}, e
	}
	if e = verifySplitFunds(ctx, tx, user, salary, balance, payment, receipt.JournalID, amount); e != nil {
		return SplitResult{}, e
	}
	rules, e := loadSplitRules(ctx, tx, user)
	if e != nil {
		return SplitResult{}, e
	}
	result, e := planSplit(amount, rules)
	if e != nil {
		return SplitResult{}, e
	}
	return persistSplit(ctx, tx, user, payment, balance, amount, rules, result, "automatic", source, "")
}

// Both routes use exactly the same posting logic. Manual runs link their receipt
// through the funding table, not the automatic-only salary_payment_id column.
func persistSplit(ctx context.Context, tx pgx.Tx, user, payment, balance uuid.UUID, amount int64, rules []splitRule, result SplitResult, executionType, source, reviewHash string) (SplitResult, error) {
	return persistSplitProvider(ctx, tx, user, payment, balance, amount, amount, rules, result, executionType, source, reviewHash, "local_sandbox")
}
func persistSplitProvider(ctx context.Context, tx pgx.Tx, user, payment, balance uuid.UUID, basis, amount int64, rules []splitRule, result SplitResult, executionType, source, reviewHash, provider string) (SplitResult, error) {
	var directPayment any = payment
	if executionType == "manual" {
		directPayment = nil
	}
	var e error
	var execution uuid.UUID
	e = tx.QueryRow(ctx, `INSERT INTO split_executions(user_id,execution_type,salary_payment_id,status,percentage_basis_kobo,eligible_amount_kobo,started_at) VALUES($1,$4,$2,'processing',$5,$3,NOW()) RETURNING id`, user, directPayment, amount, executionType, basis).Scan(&execution)
	if e != nil {
		return SplitResult{}, e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO split_execution_funding(execution_id,user_id,salary_payment_id,funded_amount_kobo) VALUES($1,$2,$3,$4)`, execution, user, payment, amount); e != nil {
		return SplitResult{}, e
	}
	accounts := map[string]string{}
	ruleMap := map[string]splitRule{}
	for _, r := range rules {
		accounts[r.ID] = r.WalletAccount
		ruleMap[r.ID] = r
	}
	prefix := "sim"
	if provider == "flutterwave" {
		prefix = "flw"
	}
	for _, a := range result.Allocations {
		allocation := uuid.New()
		var transaction any
		if a.Status == "successful" {
			dest, e := uuid.Parse(accounts[a.RuleID])
			if e != nil {
				return SplitResult{}, ErrSplitState
			}
			t, j := uuid.New(), uuid.New()
			if _, e = tx.Exec(ctx, `INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo,currency_code,description,source_description,destination_description,split_execution_id,provider,provider_environment,completed_at) VALUES($1,$2,$3,'wallet_allocation','succeeded',$4,'NGN','Sandbox salary wallet allocation','Salary balance',$5,$6,$7,'sandbox',NOW())`, t, user, prefix+"-alloc-"+allocation.String(), a.Allocated, a.DestinationName, execution, provider); e != nil {
				return SplitResult{}, e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO ledger_journals(id,user_id,transaction_id,journal_reference,journal_type,currency_code,description) VALUES($1,$2,$3,$4,'wallet_allocation','NGN','Sandbox internal wallet movement')`, j, user, t, prefix+"-alloc-journal-"+allocation.String()); e != nil {
				return SplitResult{}, e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO ledger_entries(journal_id,ledger_account_id,entry_sequence,entry_side,amount_kobo,currency_code) VALUES($1,$2,1,'debit',$4,'NGN'),($1,$3,2,'credit',$4,'NGN')`, j, balance, dest, a.Allocated); e != nil {
				return SplitResult{}, e
			}
			if _, e = tx.Exec(ctx, `UPDATE ledger_journals SET status='posted',posted_at=NOW() WHERE id=$1`, j); e != nil {
				return SplitResult{}, e
			}
			transaction = t
		}
		if a.Status == "pending_confirmation" {
			if provider != "flutterwave" {
				return SplitResult{}, ErrSplitState
			}
			t := uuid.New()
			if _, e = tx.Exec(ctx, `INSERT INTO transactions(id,user_id,reference,transaction_type,status,amount_kobo,currency_code,description,source_description,destination_description,split_execution_id,provider,provider_environment) VALUES($1,$2,$3,'beneficiary_transfer','pending',$4,'NGN','Sandbox beneficiary payout pending confirmation','Salary balance',$5,$6,'flutterwave','sandbox')`, t, user, "flw-payout-"+allocation.String(), a.Requested, a.DestinationName, execution); e != nil {
				return SplitResult{}, e
			}
			transaction = t
		}
		ruleID, e := uuid.Parse(a.RuleID)
		if e != nil {
			return SplitResult{}, ErrSplitState
		}
		destID, e := uuid.Parse(a.DestinationID)
		if e != nil {
			return SplitResult{}, ErrSplitState
		}
		if _, e = tx.Exec(ctx, `INSERT INTO split_allocations(id,split_execution_id,user_id,split_rule_id,transaction_id,rule_name_snapshot,destination_type_snapshot,destination_id_snapshot,destination_name_snapshot,allocation_type_snapshot,fixed_amount_kobo_snapshot,percentage_basis_points_snapshot,priority_snapshot,requested_amount_kobo,allocated_amount_kobo,status,failure_reason,execution_order,available_before_kobo) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`, allocation, execution, user, ruleID, transaction, a.RuleName, a.DestinationType, destID, a.DestinationName, a.AllocationType, a.Fixed, a.Points, a.Priority, a.Requested, a.Allocated, a.Status, a.Reason, int32(a.Order), a.AvailableBefore); e != nil {
			return SplitResult{}, e
		}
		if a.Status == "pending_confirmation" {
			if e = reservePayout(ctx, tx, user, balance, execution, allocation, transaction.(uuid.UUID), a, ruleMap[a.RuleID]); e != nil {
				return SplitResult{}, e
			}
		}
	}
	if _, e = tx.Exec(ctx, `UPDATE split_executions SET status=$2::text,completed_at=CASE WHEN $2::text='processing' THEN NULL ELSE NOW() END,updated_at=NOW() WHERE id=$1`, execution, result.Status); e != nil {
		return SplitResult{}, e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system',$8,'split_execution',$1,jsonb_build_object('userId',$2::uuid::text,'salaryPaymentId',$3::uuid::text,'walletAllocatedKobo',$4::bigint,'remainingKobo',$5::bigint,'simulated',true,'source',$6::text,'reviewHash',$7::text))`, execution, user, payment, result.WalletTotal, result.Remaining, source, reviewHash, map[string]string{"local_sandbox": "local_sandbox_split", "flutterwave": "flutterwave_sandbox_split"}[provider]); e != nil {
		return SplitResult{}, e
	}
	return readSplit(ctx, tx, user, execution)
}

// Conservative funding boundary: this version only accepts untouched local receipts
// and completed synthetic wallet movements. Other debit/reservation flows must be
// integrated with the same owner lock and funding model before they are enabled.
func verifySplitFunds(ctx context.Context, tx pgx.Tx, user, salary, balance, payment uuid.UUID, journal string, amount int64) error {
	var exact, blocked bool
	e := tx.QueryRow(ctx, `SELECT count(*)=2 AND count(*) FILTER(WHERE e.ledger_account_id=$2 AND e.entry_side='credit' AND e.amount_kobo=$3)=1 AND count(*) FILTER(WHERE a.account_role='provider_cash' AND a.provider='local_sandbox' AND a.provider_environment='sandbox' AND a.currency_code='NGN' AND e.entry_side='debit' AND e.amount_kobo=$3)=1 FROM ledger_entries e JOIN ledger_accounts a ON a.id=e.ledger_account_id WHERE e.journal_id=$1::text::uuid`, journal, balance, amount).Scan(&exact)
	if e != nil {
		return e
	}
	if !exact {
		return ErrSplitFunds
	}
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM split_execution_funding WHERE salary_payment_id=$1) OR EXISTS(SELECT 1 FROM transactions WHERE user_id=$2 AND status IN ('pending','processing','requires_reconciliation')) OR EXISTS(SELECT 1 FROM split_executions WHERE user_id=$2 AND (execution_type NOT IN ('automatic','manual') OR status IN ('pending','processing','requires_reconciliation'))) OR EXISTS(SELECT 1 FROM salary_payments WHERE salary_account_id=$3 AND (provider<>'local_sandbox' OR environment<>'sandbox' OR payment_origin<>'admin_sandbox' OR currency_code<>'NGN' OR status<>'confirmed'))`, payment, user, salary).Scan(&blocked)
	if e != nil {
		return e
	}
	if blocked {
		return ErrSplitFunds
	}
	// Reject unknown, draft, reversed or non-simulator salary movements. Link debits
	// to successful allocations, and credits to confirmed salary payments.
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ledger_entries le JOIN ledger_journals j ON j.id=le.journal_id JOIN transactions t ON t.id=j.transaction_id LEFT JOIN salary_payments p ON p.id=t.salary_payment_id LEFT JOIN split_allocations a ON a.transaction_id=t.id LEFT JOIN split_executions x ON x.id=t.split_execution_id LEFT JOIN split_execution_funding sf ON sf.execution_id=x.id AND sf.user_id=x.user_id LEFT JOIN salary_payments sp ON sp.id=sf.salary_payment_id AND sp.user_id=x.user_id WHERE le.ledger_account_id=$1 AND (NOT COALESCE(j.status='posted' AND j.user_id=$2 AND t.user_id=$2 AND t.status='succeeded' AND t.provider='local_sandbox' AND t.provider_environment='sandbox' AND t.currency_code='NGN' AND t.amount_kobo=le.amount_kobo AND ((le.entry_side='credit' AND j.journal_type='salary_receipt' AND t.transaction_type='admin_test_payin' AND p.user_id=$2 AND p.salary_account_id=$3 AND p.status='confirmed' AND p.amount_kobo=le.amount_kobo AND p.provider='local_sandbox' AND p.environment='sandbox' AND p.payment_origin='admin_sandbox') OR (le.entry_side='debit' AND j.journal_type='wallet_allocation' AND t.transaction_type='wallet_allocation' AND a.user_id=$2 AND a.split_execution_id=x.id AND a.status='successful' AND a.destination_type_snapshot='wallet' AND a.allocated_amount_kobo=le.amount_kobo AND x.user_id=$2 AND x.execution_type IN ('automatic','manual') AND sf.funded_amount_kobo=sp.amount_kobo AND x.percentage_basis_kobo=sp.amount_kobo AND x.eligible_amount_kobo=sp.amount_kobo AND x.status IN ('successful','partially_completed') AND sp.salary_account_id=$3 AND sp.status='confirmed' AND sp.provider='local_sandbox' AND sp.environment='sandbox' AND sp.payment_origin='admin_sandbox')),false)))`, balance, user, salary).Scan(&blocked)
	if e != nil {
		return e
	}
	if blocked {
		return ErrSplitFunds
	}
	// Each unprocessed payment must have its own posted credit; leftover funds from
	// previous salary cycles cannot substitute for a missing receipt.
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM salary_payments p WHERE p.salary_account_id=$1 AND NOT EXISTS(SELECT 1 FROM split_executions x WHERE x.salary_payment_id=p.id) AND NOT EXISTS(SELECT 1 FROM split_execution_funding f WHERE f.salary_payment_id=p.id) AND NOT EXISTS(SELECT 1 FROM transactions t JOIN ledger_journals j ON j.transaction_id=t.id JOIN ledger_entries le ON le.journal_id=j.id WHERE t.salary_payment_id=p.id AND le.ledger_account_id=$2 AND le.entry_side='credit' AND le.amount_kobo=p.amount_kobo AND j.status='posted'))`, salary, balance).Scan(&blocked)
	if e != nil {
		return e
	}
	if blocked {
		return ErrSplitFunds
	}
	var sufficient bool
	e = tx.QueryRow(ctx, `SELECT (SELECT COALESCE(SUM(CASE WHEN entry_side='credit' THEN amount_kobo ELSE -amount_kobo END),0) FROM ledger_entries WHERE ledger_account_id=$1) >= (SELECT COALESCE(SUM(p.amount_kobo),0) FROM salary_payments p WHERE p.salary_account_id=$2 AND NOT EXISTS(SELECT 1 FROM split_executions x WHERE x.salary_payment_id=p.id) AND NOT EXISTS(SELECT 1 FROM split_execution_funding f WHERE f.salary_payment_id=p.id))`, balance, salary).Scan(&sufficient)
	if e != nil {
		return e
	}
	if !sufficient {
		return ErrSplitFunds
	}
	return nil
}

func loadSplitRules(ctx context.Context, tx pgx.Tx, user uuid.UUID) ([]splitRule, error) {
	rows, e := tx.Query(ctx, `SELECT id::text,name,destination_type,COALESCE(wallet_id,beneficiary_id)::text,allocation_type,fixed_amount_kobo,percentage_basis_points,priority,created_sequence FROM split_rules WHERE user_id=$1 AND status='active' ORDER BY priority,created_sequence LIMIT 501 FOR UPDATE`, user)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []splitRule{}
	for rows.Next() {
		var r splitRule
		if e = rows.Scan(&r.ID, &r.Name, &r.DestinationType, &r.DestinationID, &r.AllocationType, &r.Fixed, &r.Points, &r.Priority, &r.Sequence); e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if len(out) > maxSplitRules {
		return nil, ErrSplitState
	}
	for i := range out {
		r := &out[i]
		var destStatus string
		switch r.DestinationType {
		case "wallet":
			e = tx.QueryRow(ctx, `SELECT name,status FROM wallets WHERE id=$1::text::uuid AND user_id=$2 FOR UPDATE`, r.DestinationID, user).Scan(&r.DestinationName, &destStatus)
			if e != nil {
				return nil, e
			}
			if destStatus != "active" {
				return nil, ErrSplitState
			}
			e = tx.QueryRow(ctx, `SELECT id::text FROM ledger_accounts WHERE wallet_id=$1::text::uuid AND user_id=$2 AND account_role='wallet_balance' AND account_type='liability' AND normal_side='credit' AND currency_code='NGN' AND status='active' FOR UPDATE`, r.DestinationID, user).Scan(&r.WalletAccount)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return nil, e
			}
		case "beneficiary":
			e = tx.QueryRow(ctx, `SELECT name,status FROM beneficiaries WHERE id=$1::text::uuid AND user_id=$2 FOR UPDATE`, r.DestinationID, user).Scan(&r.DestinationName, &destStatus)
			if e != nil {
				return nil, e
			}
			if destStatus != "active" {
				return nil, ErrSplitState
			}
		default:
			return nil, ErrSplitState
		}
	}
	return out, nil
}
