package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrEmailAlreadyRegistered = errors.New("email already registered")

const verificationTokenLifetime = 24 * time.Hour

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		pool: pool,
	}
}

type RegisterInput struct {
	FirstName       string
	LastName        string
	Email           string
	Password        string
	ConfirmPassword string
}

type RegistrationResult struct {
	UserID                uuid.UUID
	PublicID              string
	VerificationToken     string
	VerificationExpiresAt time.Time
}

// normalizeEmail trims whitespace, converts the address to lowercase
// and verifies that it has a valid email-address format.
func normalizeEmail(value string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(value))

	if len(email) == 0 || len(email) > 254 {
		return "", fmt.Errorf("invalid email address")
	}

	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return "", fmt.Errorf("invalid email address")
	}

	return email, nil
}

// validateName checks the required name fields.
func validateName(value string) (string, error) {
	name := strings.TrimSpace(value)

	if name == "" {
		return "", fmt.Errorf("name is required")
	}

	if utf8.RuneCountInString(name) > 80 {
		return "", fmt.Errorf("name cannot exceed 80 characters")
	}

	return name, nil
}

// generatePublicID creates a random PaySplit public identifier.
func generatePublicID() (string, error) {
	randomBytes := make([]byte, 12)

	if _, err := rand.Read(randomBytes); err != nil {
		return "", fmt.Errorf("failed to generate public ID: %w", err)
	}

	return "PS" + strings.ToUpper(hex.EncodeToString(randomBytes)), nil
}

// generateVerificationToken creates a secure random token.
// Only its SHA-256 hash will be saved in PostgreSQL.
func generateVerificationToken() (string, string, error) {
	randomBytes := make([]byte, 32)

	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", fmt.Errorf("failed to generate verification token: %w", err)
	}

	rawToken := base64.RawURLEncoding.EncodeToString(randomBytes)

	tokenHash := sha256.Sum256([]byte(rawToken))
	encodedHash := hex.EncodeToString(tokenHash[:])

	return rawToken, encodedHash, nil
}

func (s *Service) Register(
	ctx context.Context,
	input RegisterInput,
) (*RegistrationResult, error) {

	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("authentication database connection is unavailable")
	}

	// 1. Validate the user's names.
	firstName, err := validateName(input.FirstName)
	if err != nil {
		return nil, fmt.Errorf("first name: %w", err)
	}

	lastName, err := validateName(input.LastName)
	if err != nil {
		return nil, fmt.Errorf("last name: %w", err)
	}

	// 2. Normalize and validate the email address.
	email, err := normalizeEmail(input.Email)
	if err != nil {
		return nil, err
	}

	// 3. Confirm both password fields match.
	if input.Password != input.ConfirmPassword {
		return nil, fmt.Errorf("passwords do not match")
	}

	// 4. Check the password policy.
	if err := validatePassword(input.Password); err != nil {
		return nil, err
	}

	// 5. Check for an existing email before expensive password hashing.
	var exists bool

	err = s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM users
			WHERE LOWER(BTRIM(email)) = $1
		)
	`, email).Scan(&exists)

	if err != nil {
		return nil, fmt.Errorf("failed to check existing account: %w", err)
	}

	if exists {
		return nil, ErrEmailAlreadyRegistered
	}

	// 6. Hash the password.
	passwordHash, err := HashPassword(input.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to secure password: %w", err)
	}

	// 7. Generate the user's public ID.
	publicID, err := generatePublicID()
	if err != nil {
		return nil, err
	}

	// 8. Generate the email verification token.
	rawToken, tokenHash, err := generateVerificationToken()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().UTC().Add(verificationTokenLifetime)

	// 9. Start a database transaction.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin registration: %w", err)
	}

	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	// 10. Create the user.
	var userID uuid.UUID

	err = tx.QueryRow(ctx, `
		INSERT INTO users (
			public_id,
			first_name,
			last_name,
			email,
			password_hash
		)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`,
		publicID,
		firstName,
		lastName,
		email,
		passwordHash,
	).Scan(&userID)

	if err != nil {
		var postgresError *pgconn.PgError

		if errors.As(err, &postgresError) &&
			postgresError.Code == "23505" &&
			postgresError.ConstraintName == "users_email_unique_idx" {

			return nil, ErrEmailAlreadyRegistered
		}

		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	// 11. Save the verification token hash.
	// The original token is never stored in the database.
	_, err = tx.Exec(ctx, `
		INSERT INTO email_verification_tokens (
			user_id,
			token_hash,
			expires_at
		)
		VALUES ($1, $2, $3)
	`,
		userID,
		tokenHash,
		expiresAt,
	)

	if err != nil {
		return nil, fmt.Errorf("failed to create verification token: %w", err)
	}

	// 12. Commit user creation and token creation together.
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to complete registration: %w", err)
	}

	return &RegistrationResult{
		UserID:                userID,
		PublicID:              publicID,
		VerificationToken:     rawToken,
		VerificationExpiresAt: expiresAt,
	}, nil
}
