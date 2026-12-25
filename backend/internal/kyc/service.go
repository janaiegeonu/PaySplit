package kyc

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/janaiegeonu/PaySplit/backend/internal/users"
)

var ErrUserUnavailable = errors.New(
	"User account is unavailable",
)

// Service handles KYC-related database operations.
type Service struct {
	pool *pgxpool.Pool
}

// StatusResponse represents the information returned
// to an authenticated user about their KYC progress.
type StatusResponse struct {
	CountryCode            *string        `json:"countryCode"`
	ProfileComplete        bool           `json:"profileComplete"`
	Status                 Status         `json:"status"`
	LivenessStatus         LivenessStatus `json:"livenessStatus"`
	IdentityType           *string        `json:"identityType"`
	SupportedIdentityTypes []IdentityType `json:"supportedIdentityTypes"`
}

// NewService creates a KYC service.
func NewService(pool *pgxpool.Pool) *Service {

	return &Service{
		pool: pool,
	}
}

// GetStatus retrieves the authenticated user's current
// identity verification status.
func (s *Service) GetStatus(
	ctx context.Context,
	userID uuid.UUID,
) (*StatusResponse, error) {

	if s == nil || s.pool == nil {
		return nil, fmt.Errorf(
			"KYC database connection is unavailable",
		)
	}

	if userID == uuid.Nil {
		return nil, ErrUserUnavailable
	}

	var result StatusResponse

	var phoneNumber *string

	// Default to an empty array instead of JSON null.
	result.SupportedIdentityTypes = []IdentityType{}

	err := s.pool.QueryRow(ctx, `
		SELECT
			p.country_code::TEXT,
			p.phone_number,
			k.identity_type,
			COALESCE(k.status, 'not_started'),
			COALESCE(k.liveness_status, 'not_started')
		FROM users AS u

		LEFT JOIN user_profiles AS p
			ON p.user_id = u.id

		LEFT JOIN kyc_cases AS k
			ON k.user_id = u.id

		WHERE u.id = $1
		  AND u.account_status = 'active'
		  AND u.email_verified_at IS NOT NULL
	`,
		userID,
	).Scan(
		&result.CountryCode,
		&phoneNumber,
		&result.IdentityType,
		&result.Status,
		&result.LivenessStatus,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserUnavailable
	}

	if err != nil {
		return nil, fmt.Errorf(
			"failed to retrieve KYC status: %w",
			err,
		)
	}

	// Check whether the initial profile setup
	// has been completed.
	if result.CountryCode != nil && phoneNumber != nil {

		countryCode, _, validationErr := users.ValidateProfile(
			*result.CountryCode,
			*phoneNumber,
		)

		if validationErr == nil {

			result.ProfileComplete = true

			result.SupportedIdentityTypes =
				SupportedIdentityTypes(countryCode)
		}
	}

	return &result, nil
}
