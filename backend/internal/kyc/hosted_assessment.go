package kyc

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
)

var ErrHostedAttemptLimit = errors.New("Sandbox verification attempt limit reached; try again later")

// Explicit hosted constructor; the original local constructor and behavior remain unchanged.
func NewHostedAssessmentSessionService(pool *pgxpool.Pool, provider *bytid.Client, enc *security.Encryptor, origin string) (*SessionService, error) {
	if !hostedassessment.Allowed(pool, "hosted_customer") || provider == nil || enc == nil {
		return nil, ErrVerificationUnavailable
	}
	returnURL, err := hostedReturnURL(origin)
	if err != nil {
		return nil, err
	}
	s := NewSessionService(pool, provider, enc)
	s.hostedAssessment = true
	s.redirectURL = returnURL
	return s, nil
}
func reserveHostedAttemptBudget(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	// All hosted writers use this lock before creating a reservation. The reservation
	// and count share a transaction, including uncertain provider attempts.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(427531601432)`); err != nil {
		return err
	}
	var total, own int64
	if err := tx.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE user_id=$1) FROM kyc_attempts WHERE provider='bytid' AND environment='test' AND created_at >= clock_timestamp() - interval '24 hours'`, userID).Scan(&total, &own); err != nil {
		return err
	}
	if !hostedAttemptAvailable(total, own) {
		return ErrHostedAttemptLimit
	}
	return nil
}
