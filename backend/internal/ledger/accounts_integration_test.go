package ledger

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEnsureLedgerAccounts(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")

	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		20*time.Second,
	)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("failed to connect to test database: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("database ping failed: %v", err)
	}

	var databaseName string

	if err := pool.QueryRow(
		ctx,
		"SELECT current_database()",
	).Scan(&databaseName); err != nil {
		t.Fatalf("failed to identify database: %v", err)
	}

	if databaseName != "paysplit_test" {
		t.Fatalf("refusing to run against database %q", databaseName)
	}

	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")

	var userID uuid.UUID

	err = pool.QueryRow(ctx, `
		INSERT INTO users (
			public_id,
			first_name,
			last_name,
			email,
			password_hash
		)
		VALUES ($1, 'Account', 'Tester', $2, 'test-placeholder')
		RETURNING id
	`,
		"ACC"+suffix[:29],
		fmt.Sprintf("account-%s@example.invalid", suffix),
	).Scan(&userID)

	if err != nil {
		t.Fatalf("failed to create test user: %v", err)
	}

	// Create a successfully provisioned salary account.
	var salaryAccountID uuid.UUID

	salaryProvider := "account-test-" + suffix

	err = pool.QueryRow(ctx, `
		INSERT INTO salary_accounts (
			user_id,
			provider,
			provider_account_id,
			account_name,
			account_number_ciphertext,
			account_number_last4,
			bank_name,
			currency_code,
			status,
			provisioned_at
		)
		VALUES (
			$1, $2, $3, 'Account Test User',
			$4, '1234', 'Test Bank',
			'NGN', 'provisioned', NOW()
		)
		RETURNING id
	`,
		userID,
		salaryProvider,
		"salary-"+suffix,
		[]byte("test-encrypted-account-number"),
	).Scan(&salaryAccountID)

	if err != nil {
		t.Fatalf("failed to create test salary account: %v", err)
	}

	// Create a test Wallet.
	var walletID uuid.UUID

	err = pool.QueryRow(ctx, `
		INSERT INTO wallets (
			user_id,
			name,
			category
		)
		VALUES ($1, 'Test Savings Wallet', 'savings')
		RETURNING id
	`, userID).Scan(&walletID)

	if err != nil {
		t.Fatalf("failed to create test Wallet: %v", err)
	}

	service := NewService(pool)

	// 1. Provider cash account.
	providerCashID, err := service.EnsureProviderCashAccount(
		ctx,
		salaryProvider,
		"sandbox",
		"NGN",
	)

	if err != nil {
		t.Fatalf("failed to ensure provider cash account: %v", err)
	}

	// 2. Platform fee revenue account.
	revenueID, err := service.EnsurePlatformFeeRevenueAccount(
		ctx,
		"NGN",
	)

	if err != nil {
		t.Fatalf("failed to ensure platform revenue account: %v", err)
	}

	// 3. Salary balance account.
	salaryBalanceID, err := service.EnsureSalaryBalanceAccount(
		ctx,
		userID,
		salaryAccountID,
		"NGN",
	)

	if err != nil {
		t.Fatalf("failed to ensure salary balance account: %v", err)
	}

	// 4. Wallet balance account.
	walletBalanceID, err := service.EnsureWalletBalanceAccount(
		ctx,
		userID,
		walletID,
		"NGN",
	)

	if err != nil {
		t.Fatalf("failed to ensure Wallet balance account: %v", err)
	}

	// 5. Beneficiary payable account.
	beneficiaryID, err := service.EnsureBeneficiaryPayableAccount(
		ctx,
		userID,
		"NGN",
	)

	if err != nil {
		t.Fatalf("failed to ensure Beneficiary payable account: %v", err)
	}

	// Verify that every account returned a valid ID.
	allAccountIDs := []uuid.UUID{
		providerCashID,
		revenueID,
		salaryBalanceID,
		walletBalanceID,
		beneficiaryID,
	}

	for index, id := range allAccountIDs {
		if id == uuid.Nil {
			t.Fatalf("account %d returned an empty UUID", index+1)
		}
	}

	// The platform revenue account is shared across users.
	// It may already contain previous financial entries.
	// Record its existing balance rather than assuming zero.
	revenueBalanceBefore, err := service.GetBalance(ctx, revenueID)

	if err != nil {
		t.Fatalf("failed to retrieve initial revenue balance: %v", err)
	}

	for index, id := range allAccountIDs {
		if id == uuid.Nil {
			t.Fatalf("account %d returned an empty UUID", index+1)
		}
	}

	// Verify idempotency: requesting the same accounts again
	// should return the same IDs.
	secondSalaryID, err := service.EnsureSalaryBalanceAccount(
		ctx,
		userID,
		salaryAccountID,
		"NGN",
	)

	if err != nil {
		t.Fatalf("second salary account request failed: %v", err)
	}

	if secondSalaryID != salaryBalanceID {
		t.Fatal("salary account provisioning created a duplicate")
	}

	secondWalletID, err := service.EnsureWalletBalanceAccount(
		ctx,
		userID,
		walletID,
		"NGN",
	)

	if err != nil {
		t.Fatalf("second Wallet account request failed: %v", err)
	}

	if secondWalletID != walletBalanceID {
		t.Fatal("Wallet account provisioning created a duplicate")
	}

	secondProviderID, err := service.EnsureProviderCashAccount(
		ctx,
		salaryProvider,
		"sandbox",
		"NGN",
	)

	if err != nil {
		t.Fatalf("second provider account request failed: %v", err)
	}

	if secondProviderID != providerCashID {
		t.Fatal("provider account provisioning created a duplicate")
	}

	// New accounts should initially have zero balance.
	// These accounts are unique to this test and should start at zero.
	newAccountIDs := []uuid.UUID{
		providerCashID,
		salaryBalanceID,
		walletBalanceID,
		beneficiaryID,
	}

	for _, id := range newAccountIDs {
		balance, err := service.GetBalance(ctx, id)

		if err != nil {
			t.Fatalf("failed to retrieve account balance: %v", err)
		}

		if balance != 0 {
			t.Fatalf(
				"expected new account balance to be zero, got %d",
				balance,
			)
		}
	}

	// The shared revenue account must retain its previous balance.
	revenueBalanceAfter, err := service.GetBalance(ctx, revenueID)

	if err != nil {
		t.Fatalf("failed to retrieve final revenue balance: %v", err)
	}

	if revenueBalanceAfter != revenueBalanceBefore {
		t.Fatalf(
			"revenue account balance changed during provisioning: before=%d, after=%d",
			revenueBalanceBefore,
			revenueBalanceAfter,
		)
	}

	t.Log("Provider cash account verified")
	t.Log("Platform revenue account verified")
	t.Log("Salary balance account verified")
	t.Log("Wallet balance account verified")
	t.Log("Beneficiary payable account verified")
	t.Log("Repeated provisioning returned existing accounts")
	t.Log("New accounts have zero initial balances")
	t.Log("Shared revenue account balance remained unchanged")
}
