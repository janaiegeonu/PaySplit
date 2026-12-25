package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrInvalidVerificationToken = errors.New(
	"verification token is invalid, expired, or already used",
)

// hashVerificationToken validates and hashes a raw verification token.
// Only the hash is stored in PostgreSQL.
func hashVerificationToken(rawToken string) (string, error) {
	rawToken = strings.TrimSpace(rawToken)

	decoded, err := base64.RawURLEncoding.DecodeString(rawToken)
	if err != nil || len(decoded) != 32 {
		return "", ErrInvalidVerificationToken
	}

	hash := sha256.Sum256([]byte(rawToken))

	return hex.EncodeToString(hash[:]), nil
}

// VerifyEmail verifies a user's email using their one-time token.
//
// The user verification update and token consumption happen
// inside one database transaction.
func (s *Service) VerifyEmail(
	ctx context.Context,
	rawToken string,
) error {

	if s == nil || s.pool == nil {
		return fmt.Errorf("authentication database connection is unavailable")
	}

	tokenHash, err := hashVerificationToken(rawToken)
	if err != nil {
		return ErrInvalidVerificationToken
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin email verification: %w", err)
	}

	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	var tokenID uuid.UUID
	var userID uuid.UUID

	// Lock the token so two simultaneous requests cannot consume it twice.
	err = tx.QueryRow(ctx, `
		SELECT id, user_id
		FROM email_verification_tokens
		WHERE token_hash = $1
		  AND consumed_at IS NULL
		  AND expires_at > NOW()
		FOR UPDATE
	`,
		tokenHash,
	).Scan(&tokenID, &userID)

	if err == pgx.ErrNoRows {
		return ErrInvalidVerificationToken
	}

	if err != nil {
		return fmt.Errorf("failed to retrieve verification token: %w", err)
	}

	// Mark the user's email as verified.
	_, err = tx.Exec(ctx, `
		UPDATE users
		SET
			email_verified_at = COALESCE(email_verified_at, NOW()),
			updated_at = NOW()
		WHERE id = $1
	`,
		userID,
	)

	if err != nil {
		return fmt.Errorf("failed to verify user email: %w", err)
	}

	// Consume the token so it cannot be reused.
	_, err = tx.Exec(ctx, `
		UPDATE email_verification_tokens
		SET consumed_at = NOW()
		WHERE id = $1
		  AND consumed_at IS NULL
	`,
		tokenID,
	)

	if err != nil {
		return fmt.Errorf("failed to consume verification token: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to complete email verification: %w", err)
	}

	return nil
}
