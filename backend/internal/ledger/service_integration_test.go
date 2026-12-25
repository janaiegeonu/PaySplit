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

func TestServicePostAndGetBalance(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")

	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		20*time.Second,
	)
	defer cancel()

	// Connect to the dedicated test database.
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("failed to create test database pool: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("failed to connect to test database: %v", err)
	}

	// Safety check: never run this test against the development database.
	var databaseName string

	err = pool.QueryRow(
		ctx,
		"SELECT current_database()",
	).Scan(&databaseName)

	if err != nil {
		t.Fatalf("failed to identify database: %v", err)
	}

	if databaseName != "paysplit_test" {
		t.Fatalf(
			"refusing to run integration test against database %q",
			databaseName,
		)
	}

	// Verify that the required migrations have been applied.
	var migrationVersion int64

	err = pool.QueryRow(ctx, `
        SELECT COALESCE(MAX(version_id), 0)
        FROM goose_db_version
        WHERE is_applied = TRUE
    `).Scan(&migrationVersion)

	if err != nil {
		t.Fatalf("failed to check migrations: %v", err)
	}

	if migrationVersion < 4 {
		t.Fatalf(
			"database migration version 4 required; found %d",
			migrationVersion,
		)
	}

	// Create unique identifiers for this test run.
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")

	publicID := "TST" + suffix[:29]
	email := fmt.Sprintf("ledger-%s@example.invalid", suffix)

	var userID uuid.UUID

	err = pool.QueryRow(ctx, `
        INSERT INTO users (
            public_id,
            first_name,
            last_name,
            email,
            password_hash
        )
        VALUES ($1, 'Integration', 'Tester', $2, 'test-placeholder')
        RETURNING id
    `, publicID, email).Scan(&userID)

	if err != nil {
		t.Fatalf("failed to create test user: %v", err)
	}

	// Ensure a platform revenue account exists.
	// ON CONFLICT DO NOTHING makes repeated test runs safe.
	_, err = pool.Exec(ctx, `
        INSERT INTO ledger_accounts (
            account_code,
            account_name,
            account_role,
            account_type,
            normal_side,
            currency_code
        )
        VALUES (
            'TEST-PLATFORM-REVENUE-NGN',
            'Test Platform Revenue',
            'platform_fee_revenue',
            'income',
            'credit',
            'NGN'
        )
        ON CONFLICT DO NOTHING
    `)

	if err != nil {
		t.Fatalf("failed to create revenue account: %v", err)
	}

	var revenueAccountID uuid.UUID

	err = pool.QueryRow(ctx, `
        SELECT id
        FROM ledger_accounts
        WHERE account_role = 'platform_fee_revenue'
          AND currency_code = 'NGN'
    `).Scan(&revenueAccountID)

	if err != nil {
		t.Fatalf("failed to retrieve revenue account: %v", err)
	}

	// Create a unique provider cash account.
	providerName := "integration-test-" + suffix
	accountCode := "IT-PROVIDER-CASH-" + suffix

	var providerAccountID uuid.UUID

	err = pool.QueryRow(ctx, `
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
        VALUES ($1, 'Integration Test Cash', 'provider_cash',
                'asset', 'debit', $2, 'sandbox', 'NGN')
        RETURNING id
    `, accountCode, providerName).Scan(&providerAccountID)

	if err != nil {
		t.Fatalf("failed to create provider account: %v", err)
	}

	service := NewService(pool)

	// Record the revenue balance before posting.
	previousRevenueBalance, err := service.GetBalance(
		ctx,
		revenueAccountID,
	)

	if err != nil {
		t.Fatalf("failed to retrieve initial revenue balance: %v", err)
	}

	const amount int64 = 10000

	// Create and post a balanced financial journal.
	result, err := service.Post(ctx, PostInput{
		Transaction: TransactionInput{
			UserID:       userID,
			Reference:    "IT-TXN-" + suffix,
			Type:         "fee",
			Status:       "succeeded",
			AmountKobo:   amount,
			CurrencyCode: "NGN",
			Description:  "Ledger integration test",
		},

		Journal: JournalInput{
			Reference:    "IT-JRN-" + suffix,
			Type:         "fee",
			CurrencyCode: "NGN",
			Description:  "Testing PostgreSQL ledger integration",
		},

		Entries: []EntryInput{
			{
				AccountID:  providerAccountID,
				Side:       "debit",
				AmountKobo: amount,
				Memo:       "Test debit",
			},
			{
				AccountID:  revenueAccountID,
				Side:       "credit",
				AmountKobo: amount,
				Memo:       "Test credit",
			},
		},
	})

	if err != nil {
		t.Fatalf("failed to post ledger transaction: %v", err)
	}

	if result.TransactionID == uuid.Nil {
		t.Fatal("expected a transaction ID")
	}

	if result.JournalID == uuid.Nil {
		t.Fatal("expected a journal ID")
	}

	// Verify the provider cash balance.
	providerBalance, err := service.GetBalance(
		ctx,
		providerAccountID,
	)

	if err != nil {
		t.Fatalf("failed to retrieve provider balance: %v", err)
	}

	if providerBalance != amount {
		t.Fatalf(
			"expected provider balance %d, got %d",
			amount,
			providerBalance,
		)
	}

	// Verify the platform revenue balance.
	revenueBalance, err := service.GetBalance(
		ctx,
		revenueAccountID,
	)

	if err != nil {
		t.Fatalf("failed to retrieve revenue balance: %v", err)
	}

	expectedRevenueBalance := previousRevenueBalance + amount

	if revenueBalance != expectedRevenueBalance {
		t.Fatalf(
			"expected revenue balance %d, got %d",
			expectedRevenueBalance,
			revenueBalance,
		)
	}

	// Verify that the journal was actually posted.
	var journalStatus string

	err = pool.QueryRow(ctx, `
        SELECT status
        FROM ledger_journals
        WHERE id = $1
    `, result.JournalID).Scan(&journalStatus)

	if err != nil {
		t.Fatalf("failed to retrieve journal status: %v", err)
	}

	if journalStatus != "posted" {
		t.Fatalf("expected journal status posted, got %s", journalStatus)
	}

	t.Log("Transaction created successfully")
	t.Log("Balanced journal posted successfully")
	t.Log("Provider cash balance verified")
	t.Log("Revenue balance verified")
	t.Log("Journal status verified")
}
