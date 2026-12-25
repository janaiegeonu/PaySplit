package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRegister(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")

	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("failed to connect to test database: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("database connection failed: %v", err)
	}

	var databaseName string

	err = pool.QueryRow(ctx, `
		SELECT current_database()
	`).Scan(&databaseName)

	if err != nil {
		t.Fatalf("failed to identify test database: %v", err)
	}

	if databaseName != "paysplit_test" {
		t.Fatalf("refusing to run against database %q", databaseName)
	}

	service := NewService(pool)

	suffix := uuid.NewString()

	input := RegisterInput{
		FirstName:       "Janai",
		LastName:        "Tester",
		Email:           fmt.Sprintf("register-%s@example.invalid", suffix),
		Password:        "MyStrongTestPassword2026!",
		ConfirmPassword: "MyStrongTestPassword2026!",
	}

	// Register the user.
	result, err := service.Register(ctx, input)

	if err != nil {
		t.Fatalf("registration failed: %v", err)
	}

	if result.UserID == uuid.Nil {
		t.Fatal("registration returned an empty user ID")
	}

	if result.PublicID == "" {
		t.Fatal("registration returned an empty public ID")
	}

	if result.VerificationToken == "" {
		t.Fatal("registration returned an empty verification token")
	}

	// Verify the user was saved correctly.
	var savedEmail string
	var savedPasswordHash string
	var emailVerified bool

	err = pool.QueryRow(ctx, `
		SELECT
			email,
			password_hash,
			email_verified_at IS NOT NULL
		FROM users
		WHERE id = $1
	`, result.UserID).Scan(
		&savedEmail,
		&savedPasswordHash,
		&emailVerified,
	)

	if err != nil {
		t.Fatalf("failed to retrieve registered user: %v", err)
	}

	if savedEmail != input.Email {
		t.Fatalf("expected email %q, got %q", input.Email, savedEmail)
	}

	if savedPasswordHash == input.Password {
		t.Fatal("plaintext password was saved")
	}

	if !VerifyPassword(input.Password, savedPasswordHash) {
		t.Fatal("saved password hash did not verify")
	}

	if emailVerified {
		t.Fatal("newly registered user should not already be email verified")
	}

	// Verify that only the token hash was saved.
	expectedTokenHash := sha256.Sum256([]byte(result.VerificationToken))
	expectedTokenHashString := hex.EncodeToString(expectedTokenHash[:])

	var savedTokenHash string
	var tokenExpiresAt time.Time

	err = pool.QueryRow(ctx, `
		SELECT token_hash, expires_at
		FROM email_verification_tokens
		WHERE user_id = $1
	`, result.UserID).Scan(
		&savedTokenHash,
		&tokenExpiresAt,
	)

	if err != nil {
		t.Fatalf("failed to retrieve verification token: %v", err)
	}

	if savedTokenHash != expectedTokenHashString {
		t.Fatal("verification token hash does not match")
	}

	if savedTokenHash == result.VerificationToken {
		t.Fatal("raw verification token must not be stored")
	}

	if !tokenExpiresAt.After(time.Now()) {
		t.Fatal("verification token should not already be expired")
	}

	// Attempt a duplicate registration.
	_, err = service.Register(ctx, input)

	if !errors.Is(err, ErrEmailAlreadyRegistered) {
		t.Fatalf("expected duplicate-email error, got: %v", err)
	}

	t.Log("User account created successfully")
	t.Log("Password stored as an Argon2id hash")
	t.Log("Email verification token securely hashed")
	t.Log("New account remains unverified")
	t.Log("Duplicate registration correctly rejected")
}
