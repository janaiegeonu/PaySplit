package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) ResendVerification(
	ctx context.Context,
	emailAddress string,
) (string, error) {
	if s == nil || s.pool == nil {
		return "", fmt.Errorf("authentication database connection is unavailable")
	}

	email, err := normalizeEmail(emailAddress)
	if err != nil {
		return "", err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to begin verification resend: %w", err)
	}

	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	var userID uuid.UUID

	err = tx.QueryRow(ctx, `
		SELECT id
		FROM users
		WHERE LOWER(BTRIM(email)) = $1
		  AND email_verified_at IS NULL
		  AND account_status = 'active'
		FOR UPDATE
	`, email).Scan(&userID)

	// Do not disclose whether an email address has an account.
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}

		return "", fmt.Errorf("failed to retrieve registration: %w", err)
	}

	rawToken, tokenHash, err := generateVerificationToken()
	if err != nil {
		return "", err
	}

	// Invalidate older outstanding verification tokens.
	_, err = tx.Exec(ctx, `
		UPDATE email_verification_tokens
		SET consumed_at = NOW()
		WHERE user_id = $1
		  AND consumed_at IS NULL
	`, userID)

	if err != nil {
		return "", fmt.Errorf("failed to invalidate old verification tokens: %w", err)
	}

	expiresAt := time.Now().UTC().Add(verificationTokenLifetime)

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
		return "", fmt.Errorf("failed to create replacement token: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("failed to complete verification resend: %w", err)
	}

	return rawToken, nil
}
