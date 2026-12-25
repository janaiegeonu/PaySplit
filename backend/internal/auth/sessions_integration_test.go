package auth

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEmailVerificationAndSessions(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")

	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		45*time.Second,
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
		FirstName:       "Session",
		LastName:        "Tester",
		Email:           fmt.Sprintf("session-%s@example.invalid", suffix),
		Password:        "MyStrongSessionPassword2026!",
		ConfirmPassword: "MyStrongSessionPassword2026!",
	}

	// 1. Register the new user.
	registration, err := service.Register(ctx, input)
	if err != nil {
		t.Fatalf("registration failed: %v", err)
	}

	// 2. An unverified user cannot log in.
	_, err = service.Login(ctx, LoginInput{
		Email:    input.Email,
		Password: input.Password,
	})

	if !errors.Is(err, ErrEmailNotVerified) {
		t.Fatalf("expected email verification restriction, got: %v", err)
	}

	// 3. Verify the email.
	err = service.VerifyEmail(ctx, registration.VerificationToken)
	if err != nil {
		t.Fatalf("email verification failed: %v", err)
	}

	// 4. Verify that reusing the token is rejected.
	err = service.VerifyEmail(ctx, registration.VerificationToken)

	if !errors.Is(err, ErrInvalidVerificationToken) {
		t.Fatalf("expected reused token to be rejected, got: %v", err)
	}

	// 5. Incorrect passwords must not authenticate.
	_, err = service.Login(ctx, LoginInput{
		Email:    input.Email,
		Password: "IncorrectPassword2026!",
	})

	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected invalid credentials, got: %v", err)
	}

	// 6. Login with the correct password.
	login, err := service.Login(ctx, LoginInput{
		Email:     input.Email,
		Password:  input.Password,
		IPAddress: "127.0.0.1",
		UserAgent: "PaySplit Integration Test",
	})

	if err != nil {
		t.Fatalf("login failed: %v", err)
	}

	if login.SessionToken == "" {
		t.Fatal("login returned an empty session token")
	}

	if !login.ExpiresAt.After(time.Now()) {
		t.Fatal("session expiration must be in the future")
	}

	// 7. Authenticate the session.
	sessionUser, err := service.AuthenticateSession(
		ctx,
		login.SessionToken,
	)

	if err != nil {
		t.Fatalf("session authentication failed: %v", err)
	}

	if sessionUser.ID != registration.UserID {
		t.Fatal("session returned the wrong user")
	}

	if sessionUser.Email != input.Email {
		t.Fatalf("expected email %s, got %s", input.Email, sessionUser.Email)
	}

	// 8. Logout and revoke the session.
	err = service.RevokeSession(ctx, login.SessionToken)

	if err != nil {
		t.Fatalf("logout failed: %v", err)
	}

	// 9. A revoked session must no longer authenticate.
	_, err = service.AuthenticateSession(ctx, login.SessionToken)

	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expected revoked session to be rejected, got: %v", err)
	}

	// 10. Malformed session tokens must be rejected.
	_, err = service.AuthenticateSession(ctx, "not-a-valid-session")

	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expected malformed session to be rejected, got: %v", err)
	}

	t.Log("User email verified successfully")
	t.Log("Previously used verification token rejected")
	t.Log("Unverified login correctly blocked")
	t.Log("Incorrect password correctly rejected")
	t.Log("Verified user successfully logged in")
	t.Log("Session successfully authenticated")
	t.Log("Logout successfully revoked session")
	t.Log("Revoked session correctly rejected")
}
