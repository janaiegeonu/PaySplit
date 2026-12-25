package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrEmailNotVerified   = errors.New("email verification is required")
	ErrAccountUnavailable = errors.New("account is unavailable")
	ErrInvalidSession     = errors.New("session is invalid or expired")
)

const sessionLifetime = 7 * 24 * time.Hour

type LoginInput struct {
	Email     string
	Password  string
	IPAddress string
	UserAgent string
}

// Never serialize this structure directly in an HTTP response.
// SessionToken must only be delivered through a secure cookie.
type LoginResult struct {
	UserID       uuid.UUID
	PublicID     string
	SessionToken string
	ExpiresAt    time.Time
}

type SessionUser struct {
	ID        uuid.UUID
	PublicID  string
	Email     string
	FirstName string
	LastName  string
}

// Generate a dummy password hash once.
// This helps make nonexistent-account login attempts
// take a similar password-verification path.
var (
	dummyHashOnce sync.Once
	dummyHash     string
	dummyHashErr  error
)

func getDummyPasswordHash() (string, error) {
	dummyHashOnce.Do(func() {
		dummyHash, dummyHashErr = HashPassword(
			"DummyPasswordForTimingOnly2026!",
		)
	})

	return dummyHash, dummyHashErr
}

func generateSessionToken() (string, string, error) {
	randomBytes := make([]byte, 32)

	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", fmt.Errorf("failed to generate session token: %w", err)
	}

	rawToken := base64.RawURLEncoding.EncodeToString(randomBytes)

	hash := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(hash[:])

	return rawToken, tokenHash, nil
}

func hashSessionToken(rawToken string) (string, error) {
	rawToken = strings.TrimSpace(rawToken)

	decoded, err := base64.RawURLEncoding.DecodeString(rawToken)
	if err != nil || len(decoded) != 32 {
		return "", ErrInvalidSession
	}

	hash := sha256.Sum256([]byte(rawToken))

	return hex.EncodeToString(hash[:]), nil
}

// Login authenticates a user and creates a database-backed session.
func (s *Service) loginBeforePasswordRecheck(
	ctx context.Context,
	input LoginInput,
) (*LoginResult, error) {

	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("authentication database connection is unavailable")
	}

	email, err := normalizeEmail(input.Email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	if !utf8.ValidString(input.Password) ||
		input.Password == "" ||
		utf8.RuneCountInString(input.Password) > maxPasswordLength {
		return nil, ErrInvalidCredentials
	}

	ipAddress := strings.TrimSpace(input.IPAddress)

	if ipAddress != "" && net.ParseIP(ipAddress) == nil {
		return nil, fmt.Errorf("invalid IP address")
	}

	if len(input.UserAgent) > 512 {
		return nil, fmt.Errorf("user agent is too long")
	}

	// Retrieve the account.
	var userID uuid.UUID
	var publicID string
	var passwordHash string
	var emailVerified bool
	var accountStatus string

	err = s.pool.QueryRow(ctx, `
		SELECT
			id,
			public_id,
			password_hash,
			email_verified_at IS NOT NULL,
			account_status
		FROM users
		WHERE LOWER(BTRIM(email)) = $1
	`, email).Scan(
		&userID,
		&publicID,
		&passwordHash,
		&emailVerified,
		&accountStatus,
	)

	if err == pgx.ErrNoRows {
		dummyHash, hashErr := getDummyPasswordHash()
		if hashErr != nil {
			return nil, fmt.Errorf("password verification unavailable: %w", hashErr)
		}

		VerifyPassword(input.Password, dummyHash)

		return nil, ErrInvalidCredentials
	}

	if err != nil {
		return nil, fmt.Errorf("failed to retrieve login account: %w", err)
	}

	// Verify the password before revealing the account's status.
	if !VerifyPassword(input.Password, passwordHash) {
		return nil, ErrInvalidCredentials
	}

	if accountStatus != "active" {
		return nil, ErrAccountUnavailable
	}

	if !emailVerified {
		return nil, ErrEmailNotVerified
	}

	// Generate an opaque session token.
	rawToken, tokenHash, err := generateSessionToken()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().UTC().Add(sessionLifetime)

	// Create the session only if the account remains active
	// and email verification is still complete.
	var sessionID uuid.UUID

	err = s.pool.QueryRow(ctx, `
		INSERT INTO user_sessions (
			user_id,
			token_hash,
			expires_at,
			ip_address,
			user_agent
		)
		SELECT
			id,
			$2,
			$3,
			NULLIF($4, '')::inet,
			NULLIF($5, '')
		FROM users
		WHERE id = $1
		  AND account_status = 'active'
		  AND email_verified_at IS NOT NULL
		RETURNING id
	`,
		userID,
		tokenHash,
		expiresAt,
		ipAddress,
		input.UserAgent,
	).Scan(&sessionID)

	if err == pgx.ErrNoRows {
		return nil, ErrAccountUnavailable
	}

	if err != nil {
		return nil, fmt.Errorf("failed to create login session: %w", err)
	}

	return &LoginResult{
		UserID:       userID,
		PublicID:     publicID,
		SessionToken: rawToken,
		ExpiresAt:    expiresAt,
	}, nil
}

// AuthenticateSession validates a session token and returns its owner.
func (s *Service) AuthenticateSession(
	ctx context.Context,
	rawToken string,
) (*SessionUser, error) {

	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("authentication database connection is unavailable")
	}

	tokenHash, err := hashSessionToken(rawToken)
	if err != nil {
		return nil, ErrInvalidSession
	}

	var user SessionUser

	err = s.pool.QueryRow(ctx, `
		SELECT
			u.id,
			u.public_id,
			u.email,
			u.first_name,
			u.last_name
		FROM user_sessions AS sessions
		INNER JOIN users AS u
			ON u.id = sessions.user_id
		WHERE sessions.token_hash = $1
		  AND sessions.revoked_at IS NULL
		  AND sessions.expires_at > NOW()
		  AND u.account_status = 'active'
		  AND u.email_verified_at IS NOT NULL
	`,
		tokenHash,
	).Scan(
		&user.ID,
		&user.PublicID,
		&user.Email,
		&user.FirstName,
		&user.LastName,
	)

	if err == pgx.ErrNoRows {
		return nil, ErrInvalidSession
	}

	if err != nil {
		return nil, fmt.Errorf("failed to authenticate session: %w", err)
	}

	return &user, nil
}

// RevokeSession invalidates a session token.
// Repeated logout requests are harmless.
func (s *Service) RevokeSession(
	ctx context.Context,
	rawToken string,
) error {

	if s == nil || s.pool == nil {
		return fmt.Errorf("authentication database connection is unavailable")
	}

	tokenHash, err := hashSessionToken(rawToken)
	if err != nil {
		return ErrInvalidSession
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE user_sessions
		SET revoked_at = NOW()
		WHERE token_hash = $1
		  AND revoked_at IS NULL
	`,
		tokenHash,
	)

	if err != nil {
		return fmt.Errorf("failed to revoke session: %w", err)
	}

	return nil
}
