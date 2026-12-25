package salarypayments

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
)

// PostSyntheticReceipt is only called by the local operator command, never a customer route.
// KYC and salary account locks remain held until receipt, journal and audit commit together.
func PostSyntheticReceipt(ctx context.Context, pool *pgxpool.Pool, env string, user uuid.UUID, reference string, amount int64) (Receipt, error) {
	if pool == nil || !AllowedEnvironment(env) || !AllowedDatabase(pool.Config().ConnConfig.Host, pool.Config().ConnConfig.Database) {
		return Receipt{}, ErrUnsafeEnvironment
	}
	if user == uuid.Nil || Validate(reference, amount) != nil || strings.HasPrefix(reference, "sim-admin-") {
		return Receipt{}, ErrInvalid
	}
	for _, fallback := range pool.Config().ConnConfig.Fallbacks {
		if !AllowedDatabase(fallback.Host, pool.Config().ConnConfig.Database) {
			return Receipt{}, ErrUnsafeEnvironment
		}
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Receipt{}, err
	}
	defer rollback(tx)
	r, err := postInTx(ctx, tx, user, reference, amount)
	if err != nil {
		return Receipt{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Receipt{}, fmt.Errorf("commit result uncertain; retry the SAME reference: %w", err)
	}
	return r, nil
}
func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func postInTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, ref string, amount int64) (Receipt, error) {
	return postInTxSource(ctx, tx, user, ref, amount, "local_operator_cli")
}

func postInTxSource(ctx context.Context, tx pgx.Tx, user uuid.UUID, ref string, amount int64, source string) (Receipt, error) {
	if user == uuid.Nil || Validate(ref, amount) != nil {
		return Receipt{}, ErrInvalid
	}
	var db string
	if e := tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil {
		return Receipt{}, e
	}
	if db != "paysplit_dev" && db != "paysplit_test" {
		return Receipt{}, ErrUnsafeEnvironment
	}
	if e := kyc.RequireSandboxFinancialEligibility(ctx, tx, user, "test"); e != nil {
		return Receipt{}, e
	}
	var salary uuid.UUID
	e := tx.QueryRow(ctx, `SELECT id FROM salary_accounts WHERE user_id=$1 AND provider='local_sandbox' AND environment='test' AND status='provisioned' AND currency_code='NGN' AND bank_code='SIMULATOR' AND provider_account_id='local-salary-'||id::text AND provisioned_at IS NOT NULL AND octet_length(account_number_ciphertext)>0 FOR UPDATE`, user).Scan(&salary)
	if errors.Is(e, pgx.ErrNoRows) {
		return Receipt{}, ErrUnavailable
	}
	if e != nil {
		return Receipt{}, e
	}
	// Serialize a reference across users as well as same-user retries. Hash collisions only serialize unrelated references.
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('paysplit-local-payin:'||$1::text,0))`, ref); e != nil {
		return Receipt{}, e
	}
	var existing uuid.UUID
	e = tx.QueryRow(ctx, `SELECT id FROM salary_payments WHERE provider='local_sandbox' AND environment='sandbox' AND provider_payment_reference=$1`, ref).Scan(&existing)
	if e == nil {
		r, e := readReceipt(ctx, tx, user, existing)
		if errors.Is(e, pgx.ErrNoRows) {
			return Receipt{}, ErrConflict
		}
		if e != nil {
			return Receipt{}, e
		}
		var matches bool
		if e = tx.QueryRow(ctx, `SELECT salary_account_id=$2 AND status='confirmed' AND amount_kobo=$3 FROM salary_payments WHERE id=$1`, existing, salary, amount).Scan(&matches); e != nil {
			return Receipt{}, e
		}
		if !matches || r.Status != "confirmed" {
			return Receipt{}, ErrConflict
		}
		r.Replayed = true
		return r, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return Receipt{}, e
	}
	// These accounts are created within the receipt transaction, not by separate pool calls.
	if _, e = tx.Exec(ctx, `INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,provider,provider_environment,currency_code) VALUES('provider_cash:local_sandbox:sandbox:NGN','Local simulator cash (synthetic)','provider_cash','asset','debit','local_sandbox','sandbox','NGN') ON CONFLICT(provider,provider_environment,currency_code) WHERE account_role='provider_cash' DO NOTHING`); e != nil {
		return Receipt{}, e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO ledger_accounts(account_code,account_name,account_role,account_type,normal_side,user_id,salary_account_id,currency_code) VALUES('salary_balance:'||$2::uuid::text,'Salary balance (synthetic)','salary_balance','liability','credit',$1,$2,'NGN') ON CONFLICT(salary_account_id) WHERE account_role='salary_balance' DO NOTHING`, user, salary); e != nil {
		return Receipt{}, e
	}
	var cash, balance uuid.UUID
	if e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE account_role='provider_cash' AND provider='local_sandbox' AND provider_environment='sandbox' AND currency_code='NGN' AND account_type='asset' AND normal_side='debit' AND status='active' FOR UPDATE`).Scan(&cash); e != nil {
		return Receipt{}, e
	}
	if e = tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE account_role='salary_balance' AND salary_account_id=$1 AND user_id=$2 AND currency_code='NGN' AND account_type='liability' AND normal_side='credit' AND status='active' FOR UPDATE`, salary, user).Scan(&balance); e != nil {
		return Receipt{}, e
	}
	var payment, transaction, journal uuid.UUID
	if e = tx.QueryRow(ctx, `INSERT INTO salary_payments(user_id,salary_account_id,provider,environment,provider_payment_reference,payment_origin,amount_kobo,currency_code,status,confirmed_at) VALUES($1,$2,'local_sandbox','sandbox',$3,'admin_sandbox',$4,'NGN','confirmed',NOW()) RETURNING id`, user, salary, ref, amount).Scan(&payment); e != nil {
		return Receipt{}, e
	}
	if e = tx.QueryRow(ctx, `INSERT INTO transactions(user_id,reference,transaction_type,status,amount_kobo,currency_code,description,source_description,destination_description,salary_payment_id,provider,provider_environment,provider_reference,completed_at) VALUES($1,$2,'admin_test_payin','succeeded',$3,'NGN','Synthetic salary receipt - no real funds','Local simulator','Salary balance',$4,'local_sandbox','sandbox',$5,NOW()) RETURNING id`, user, "sim-pay-"+payment.String(), amount, payment, ref).Scan(&transaction); e != nil {
		return Receipt{}, e
	}
	if e = tx.QueryRow(ctx, `INSERT INTO ledger_journals(user_id,transaction_id,journal_reference,journal_type,currency_code,description) VALUES($1,$2,$3,'salary_receipt','NGN','Local synthetic salary receipt') RETURNING id`, user, transaction, "sim-journal-"+payment.String()).Scan(&journal); e != nil {
		return Receipt{}, e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO ledger_entries(journal_id,ledger_account_id,entry_sequence,entry_side,amount_kobo,currency_code) VALUES($1,$2,1,'debit',$4,'NGN'),($1,$3,2,'credit',$4,'NGN')`, journal, cash, balance, amount); e != nil {
		return Receipt{}, e
	}
	if _, e = tx.Exec(ctx, `UPDATE ledger_journals SET status='posted',posted_at=NOW() WHERE id=$1`, journal); e != nil {
		return Receipt{}, e
	}
	// System journal provenance. The admin path adds a separate authenticated actor audit in the same transaction.
	if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','local_sandbox_payin','salary_payment',$1,jsonb_build_object('userId',$2::uuid::text,'reference',$3::text,'amountKobo',$4::bigint,'source',$5::text,'databaseRole',current_user,'simulated',true))`, payment, user, ref, amount, source); e != nil {
		return Receipt{}, e
	}
	return readReceipt(ctx, tx, user, payment)
}

func readReceipt(ctx context.Context, tx pgx.Tx, user, payment uuid.UUID) (Receipt, error) {
	var r Receipt
	e := tx.QueryRow(ctx, `SELECT p.id::text,p.provider_payment_reference,t.id::text,j.id::text,p.amount_kobo,p.currency_code::text,p.received_at,p.status,p.provider,p.environment,p.payment_origin FROM salary_payments p JOIN transactions t ON t.salary_payment_id=p.id AND t.user_id=p.user_id JOIN ledger_journals j ON j.transaction_id=t.id AND j.user_id=p.user_id WHERE p.user_id=$1 AND p.id=$2 AND p.provider='local_sandbox' AND p.environment='sandbox' AND p.payment_origin='admin_sandbox' AND p.currency_code='NGN' AND t.transaction_type='admin_test_payin' AND t.status='succeeded' AND t.amount_kobo=p.amount_kobo AND t.currency_code=p.currency_code AND t.provider=p.provider AND t.provider_environment=p.environment AND t.provider_reference=p.provider_payment_reference AND j.status='posted' AND j.journal_type='salary_receipt' AND j.currency_code=p.currency_code`, user, payment).Scan(&r.ID, &r.Reference, &r.TransactionID, &r.JournalID, &r.AmountKobo, &r.Currency, &r.ReceivedAt, &r.Status, &r.Provider, &r.Environment, &r.PaymentOrigin)
	r.NetKobo = r.AmountKobo
	r.Simulated = true
	return r, e
}
