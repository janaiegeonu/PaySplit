package users

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrProfileUserUnavailable = errors.New(
	"Profile user is unavailable",
)

// Service handles profile-related database operations.
type Service struct {
	pool *pgxpool.Pool
}

// Profile represents the user's onboarding profile.
type Profile struct {
	CountryCode     *string `json:"countryCode"`
	PhoneNumber     *string `json:"phoneNumber"`
	ProfileComplete bool    `json:"profileComplete"`
}

// UpdateProfileInput contains the editable profile fields.
type UpdateProfileInput struct {
	CountryCode string
	PhoneNumber string
}

// NewService creates a profile service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		pool: pool,
	}
}

// GetProfile retrieves the profile belonging to a user.
func (s *Service) GetProfile(
	ctx context.Context,
	userID uuid.UUID,
) (*Profile, error) {

	if s == nil || s.pool == nil {
		return nil, fmt.Errorf(
			"profile database connection is unavailable",
		)
	}

	if userID == uuid.Nil {
		return nil, ErrProfileUserUnavailable
	}

	var profile Profile

	err := s.pool.QueryRow(ctx, `
		SELECT
			p.country_code::TEXT,
			p.phone_number
		FROM users AS u
		LEFT JOIN user_profiles AS p
			ON p.user_id = u.id
		WHERE u.id = $1
		  AND u.account_status = 'active'
		  AND u.email_verified_at IS NOT NULL
	`,
		userID,
	).Scan(
		&profile.CountryCode,
		&profile.PhoneNumber,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrProfileUserUnavailable
	}

	if err != nil {
		return nil, fmt.Errorf(
			"failed to retrieve user profile: %w",
			err,
		)
	}

	profile.ProfileComplete = isProfileComplete(
		profile.CountryCode,
		profile.PhoneNumber,
	)

	return &profile, nil
}

// UpdateProfile creates or updates a user's profile.
func (s *Service) UpdateProfile(
	ctx context.Context,
	userID uuid.UUID,
	input UpdateProfileInput,
) (*Profile, error) {

	if s == nil || s.pool == nil {
		return nil, fmt.Errorf(
			"profile database connection is unavailable",
		)
	}

	if userID == uuid.Nil {
		return nil, ErrProfileUserUnavailable
	}

	// Validate again at the service level so callers
	// cannot bypass validation.
	countryCode, phoneNumber, err := ValidateProfile(
		input.CountryCode,
		input.PhoneNumber,
	)

	if err != nil {
		return nil, err
	}

	var profile Profile

	err = s.pool.QueryRow(ctx, `
		INSERT INTO user_profiles (
			user_id,
			country_code,
			phone_number
		)
		SELECT
			u.id,
			$2,
			$3
		FROM users AS u
		WHERE u.id = $1
		  AND u.account_status = 'active'
		  AND u.email_verified_at IS NOT NULL

		ON CONFLICT (user_id)
		DO UPDATE SET
			country_code = EXCLUDED.country_code,
			phone_number = EXCLUDED.phone_number,
			updated_at = NOW()

		RETURNING
			country_code::TEXT,
			phone_number
	`,
		userID,
		countryCode,
		phoneNumber,
	).Scan(
		&profile.CountryCode,
		&profile.PhoneNumber,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrProfileUserUnavailable
	}

	if err != nil {
		return nil, fmt.Errorf(
			"failed to save user profile: %w",
			err,
		)
	}

	profile.ProfileComplete = isProfileComplete(
		profile.CountryCode,
		profile.PhoneNumber,
	)

	return &profile, nil
}

// isProfileComplete determines whether the initial
// profile onboarding requirements have been satisfied.
func isProfileComplete(
	countryCode *string,
	phoneNumber *string,
) bool {

	if countryCode == nil || phoneNumber == nil {
		return false
	}

	_, _, err := ValidateProfile(
		*countryCode,
		*phoneNumber,
	)

	return err == nil
}
