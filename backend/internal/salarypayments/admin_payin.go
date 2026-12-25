package salarypayments

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
)

// AdminPayinPreview is an estimate, not a posted receipt or successful payout.
type AdminPayinPreview struct {
	SalaryAccountID     string      `json:"salaryAccountId"`
	MaskedAccountNumber string      `json:"maskedAccountNumber"`
	EstimatedSplit      SplitResult `json:"estimatedSplit"`
}

// PreviewAdminPayinInTx is only for the local authenticated admin service.
// Owner, salary account, rules and destinations stay locked until the caller
// commits/rolls back. Execute rechecks the preview in its own transaction.
func PreviewAdminPayinInTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, amount int64) (AdminPayinPreview, error) {
	var p AdminPayinPreview
	if tx == nil || user == uuid.Nil || Validate("sim-preview", amount) != nil {
		return p, ErrInvalid
	}
	var db string
	if e := tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil {
		return p, e
	}
	if db != "paysplit_dev" && db != "paysplit_test" {
		return p, ErrUnsafeEnvironment
	}
	if e := kyc.RequireSandboxFinancialEligibility(ctx, tx, user, "test"); e != nil {
		return p, e
	}
	e := tx.QueryRow(ctx, `SELECT id::text,'******'||account_number_last4::text FROM salary_accounts WHERE user_id=$1 AND provider='local_sandbox' AND environment='test' AND status='provisioned' AND currency_code='NGN' AND bank_code='SIMULATOR' AND provider_account_id='local-salary-'||id::text AND provisioned_at IS NOT NULL AND octet_length(account_number_ciphertext)>0 FOR UPDATE`, user).Scan(&p.SalaryAccountID, &p.MaskedAccountNumber)
	if errors.Is(e, pgx.ErrNoRows) {
		return p, ErrUnavailable
	}
	if e != nil {
		return p, e
	}
	rules, e := loadSplitRules(ctx, tx, user)
	if e != nil {
		return p, e
	}
	p.EstimatedSplit, e = planSplit(amount, rules)
	return p, e
}

// ExecuteAdminPayinInTx reuses the verified receipt and split engine. The
// authenticated admin service must check permission, confirmation and review
// first, then commit the receipt, split and actor audit in the SAME transaction.
// The reference is generated server-side from a fresh run UUID, not supplied
// by an HTTP client. An existing reference is never adopted as a new admin run.
func ExecuteAdminPayinInTx(ctx context.Context, tx pgx.Tx, user, run uuid.UUID, amount int64) (Receipt, SplitResult, error) {
	if tx == nil || run == uuid.Nil {
		return Receipt{}, SplitResult{}, ErrInvalid
	}
	r, e := postInTxSource(ctx, tx, user, "sim-admin-"+run.String(), amount, "local_admin_http")
	if e != nil {
		return Receipt{}, SplitResult{}, e
	}
	if r.Replayed {
		return Receipt{}, SplitResult{}, ErrConflict
	}
	payment, e := uuid.Parse(r.ID)
	if e != nil {
		return Receipt{}, SplitResult{}, ErrSplitState
	}
	s, e := splitInTxSource(ctx, tx, user, payment, "local_admin_http")
	if e != nil {
		return Receipt{}, SplitResult{}, e
	}
	if s.Replayed {
		return Receipt{}, SplitResult{}, ErrConflict
	}
	return r, s, nil
}
