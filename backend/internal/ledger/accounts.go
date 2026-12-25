package ledger

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// validateAccountCurrency checks that a currency is represented
// by three uppercase ASCII letters.
func validateAccountCurrency(currency string) error {
	if len(currency) != 3 {
		return fmt.Errorf("currency must contain exactly three characters")
	}

	for _, char := range currency {
		if char < 'A' || char > 'Z' {
			return fmt.Errorf("currency must contain uppercase letters")
		}
	}

	return nil
}

// EnsureProviderCashAccount creates or retrieves a system account
// representing funds held through a payment provider.
func (s *Service) EnsureProviderCashAccount(
	ctx context.Context,
	provider string,
	environment string,
	currency string,
) (uuid.UUID, error) {

	if s == nil || s.pool == nil {
		return uuid.Nil, fmt.Errorf("ledger database connection is unavailable")
	}

	provider = strings.TrimSpace(provider)
	currency = strings.ToUpper(strings.TrimSpace(currency))

	if provider == "" || len(provider) > 80 {
		return uuid.Nil, fmt.Errorf("invalid provider name")
	}

	if environment != "sandbox" && environment != "live" {
		return uuid.Nil, fmt.Errorf("environment must be sandbox or live")
	}

	if err := validateAccountCurrency(currency); err != nil {
		return uuid.Nil, err
	}

	accountCode := fmt.Sprintf(
		"provider_cash:%s:%s:%s",
		provider,
		environment,
		currency,
	)

	_, err := s.pool.Exec(ctx, `
		INSERT INTO ledger_accounts (
			account_code,
			account_name,
			account_role,
			account_type,
			normal_side,
			provider,
			provider_environment,
			currency_code
		)
		VALUES (
			$1,
			$2,
			'provider_cash',
			'asset',
			'debit',
			$3,
			$4,
			$5
		)
		ON CONFLICT (
			provider,
			provider_environment,
			currency_code
		)
		WHERE account_role = 'provider_cash'
		DO NOTHING
	`,
		accountCode,
		provider+" Provider Cash",
		provider,
		environment,
		currency,
	)

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create provider cash account: %w", err)
	}

	var accountID uuid.UUID

	err = s.pool.QueryRow(ctx, `
		SELECT id
		FROM ledger_accounts
		WHERE account_role = 'provider_cash'
		  AND provider = $1
		  AND provider_environment = $2
		  AND currency_code = $3
	`,
		provider,
		environment,
		currency,
	).Scan(&accountID)

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to retrieve provider cash account: %w", err)
	}

	return accountID, nil
}

// EnsurePlatformFeeRevenueAccount creates or retrieves
// PaySplit's platform fee revenue account.
func (s *Service) EnsurePlatformFeeRevenueAccount(
	ctx context.Context,
	currency string,
) (uuid.UUID, error) {

	if s == nil || s.pool == nil {
		return uuid.Nil, fmt.Errorf("ledger database connection is unavailable")
	}

	currency = strings.ToUpper(strings.TrimSpace(currency))

	if err := validateAccountCurrency(currency); err != nil {
		return uuid.Nil, err
	}

	accountCode := "platform_fee_revenue:" + currency

	_, err := s.pool.Exec(ctx, `
		INSERT INTO ledger_accounts (
			account_code,
			account_name,
			account_role,
			account_type,
			normal_side,
			currency_code
		)
		VALUES (
			$1,
			'PaySplit Platform Fee Revenue',
			'platform_fee_revenue',
			'income',
			'credit',
			$2
		)
		ON CONFLICT (currency_code)
		WHERE account_role = 'platform_fee_revenue'
		DO NOTHING
	`,
		accountCode,
		currency,
	)

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create platform revenue account: %w", err)
	}

	var accountID uuid.UUID

	err = s.pool.QueryRow(ctx, `
		SELECT id
		FROM ledger_accounts
		WHERE account_role = 'platform_fee_revenue'
		  AND currency_code = $1
	`,
		currency,
	).Scan(&accountID)

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to retrieve platform revenue account: %w", err)
	}

	return accountID, nil
}

// EnsureSalaryBalanceAccount creates or retrieves the
// ledger account associated with a user's salary account.
//
// Only successfully provisioned salary accounts qualify.
func (s *Service) EnsureSalaryBalanceAccount(
	ctx context.Context,
	userID uuid.UUID,
	salaryAccountID uuid.UUID,
	currency string,
) (uuid.UUID, error) {

	if s == nil || s.pool == nil {
		return uuid.Nil, fmt.Errorf("ledger database connection is unavailable")
	}

	if userID == uuid.Nil || salaryAccountID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("user ID and salary account ID are required")
	}

	currency = strings.ToUpper(strings.TrimSpace(currency))

	if err := validateAccountCurrency(currency); err != nil {
		return uuid.Nil, err
	}

	accountCode := "salary_balance:" + salaryAccountID.String()

	_, err := s.pool.Exec(ctx, `
		INSERT INTO ledger_accounts (
			account_code,
			account_name,
			account_role,
			account_type,
			normal_side,
			user_id,
			salary_account_id,
			currency_code
		)
		SELECT
			$1,
			'User Salary Balance',
			'salary_balance',
			'liability',
			'credit',
			user_id,
			id,
			currency_code
		FROM salary_accounts
		WHERE id = $2
		  AND user_id = $3
		  AND currency_code = $4
		  AND status = 'provisioned'
		ON CONFLICT (salary_account_id)
		WHERE account_role = 'salary_balance'
		DO NOTHING
	`,
		accountCode,
		salaryAccountID,
		userID,
		currency,
	)

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create salary balance account: %w", err)
	}

	var accountID uuid.UUID

	err = s.pool.QueryRow(ctx, `
		SELECT id
		FROM ledger_accounts
		WHERE account_role = 'salary_balance'
		  AND salary_account_id = $1
		  AND user_id = $2
		  AND currency_code = $3
	`,
		salaryAccountID,
		userID,
		currency,
	).Scan(&accountID)

	if err == pgx.ErrNoRows {
		return uuid.Nil, fmt.Errorf(
			"salary account does not exist, is not provisioned, or does not belong to this user",
		)
	}

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to retrieve salary balance account: %w", err)
	}

	return accountID, nil
}

// EnsureWalletBalanceAccount creates or retrieves
// the ledger account associated with a user's Wallet.
func (s *Service) EnsureWalletBalanceAccount(
	ctx context.Context,
	userID uuid.UUID,
	walletID uuid.UUID,
	currency string,
) (uuid.UUID, error) {

	if s == nil || s.pool == nil {
		return uuid.Nil, fmt.Errorf("ledger database connection is unavailable")
	}

	if userID == uuid.Nil || walletID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("user ID and Wallet ID are required")
	}

	currency = strings.ToUpper(strings.TrimSpace(currency))

	if err := validateAccountCurrency(currency); err != nil {
		return uuid.Nil, err
	}

	accountCode := "wallet_balance:" + walletID.String()

	_, err := s.pool.Exec(ctx, `
		INSERT INTO ledger_accounts (
			account_code,
			account_name,
			account_role,
			account_type,
			normal_side,
			user_id,
			wallet_id,
			currency_code
		)
		SELECT
			$1,
			name || ' Balance',
			'wallet_balance',
			'liability',
			'credit',
			user_id,
			id,
			$3
		FROM wallets
		WHERE id = $2
		  AND user_id = $4
		ON CONFLICT (wallet_id)
		WHERE account_role = 'wallet_balance'
		DO NOTHING
	`,
		accountCode,
		walletID,
		currency,
		userID,
	)

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create Wallet balance account: %w", err)
	}

	var accountID uuid.UUID

	err = s.pool.QueryRow(ctx, `
		SELECT id
		FROM ledger_accounts
		WHERE account_role = 'wallet_balance'
		  AND wallet_id = $1
		  AND user_id = $2
		  AND currency_code = $3
	`,
		walletID,
		userID,
		currency,
	).Scan(&accountID)

	if err == pgx.ErrNoRows {
		return uuid.Nil, fmt.Errorf(
			"Wallet does not exist or does not belong to this user",
		)
	}

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to retrieve Wallet balance account: %w", err)
	}

	return accountID, nil
}

// EnsureBeneficiaryPayableAccount creates or retrieves
// a user's external Beneficiary payable account.
func (s *Service) EnsureBeneficiaryPayableAccount(
	ctx context.Context,
	userID uuid.UUID,
	currency string,
) (uuid.UUID, error) {

	if s == nil || s.pool == nil {
		return uuid.Nil, fmt.Errorf("ledger database connection is unavailable")
	}

	if userID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("user ID is required")
	}

	currency = strings.ToUpper(strings.TrimSpace(currency))

	if err := validateAccountCurrency(currency); err != nil {
		return uuid.Nil, err
	}

	accountCode := fmt.Sprintf(
		"beneficiary_payable:%s:%s",
		userID,
		currency,
	)

	_, err := s.pool.Exec(ctx, `
		INSERT INTO ledger_accounts (
			account_code,
			account_name,
			account_role,
			account_type,
			normal_side,
			user_id,
			currency_code
		)
		VALUES (
			$1,
			'User Beneficiary Payable',
			'beneficiary_payable',
			'liability',
			'credit',
			$2,
			$3
		)
		ON CONFLICT (user_id, currency_code)
		WHERE account_role = 'beneficiary_payable'
		DO NOTHING
	`,
		accountCode,
		userID,
		currency,
	)

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create Beneficiary payable account: %w", err)
	}

	var accountID uuid.UUID

	err = s.pool.QueryRow(ctx, `
		SELECT id
		FROM ledger_accounts
		WHERE account_role = 'beneficiary_payable'
		  AND user_id = $1
		  AND currency_code = $2
	`,
		userID,
		currency,
	).Scan(&accountID)

	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to retrieve Beneficiary payable account: %w", err)
	}

	return accountID, nil
}
