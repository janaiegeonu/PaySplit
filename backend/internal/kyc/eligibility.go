package kyc

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/users"
)

var ErrFinancialEligibilityRequired = errors.New("Sandbox financial eligibility is required")

// EligibilityResult exposes a decision, not identity information. This release
// has no path to real-money eligibility, even when a sandbox case is approved.
type EligibilityResult struct {
	AttemptID          *uuid.UUID `json:"attemptId"`
	Status             string     `json:"status"`
	Environment        string     `json:"environment"`
	AccountMatchStatus string     `json:"accountMatchStatus"`
	ProfileComplete    bool       `json:"profileComplete"`
	SandboxEligible    bool       `json:"sandboxEligible"`
	RealMoneyEligible  bool       `json:"realMoneyEligible"`
	Reason             string     `json:"reason"`
}

// readEligibilityLocked acquires locks in user -> profile -> case -> attempt
// order. Keep the transaction open through any protected local financial write.
func readEligibilityLocked(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (eligibilityEvidence, *uuid.UUID, error) {
	e := eligibilityEvidence{Status: "not_started", MatchStatus: "not_checked"}
	if userID == uuid.Nil {
		return e, nil, ErrUserUnavailable
	}
	var version int64
	err := tx.QueryRow(ctx, `SELECT kyc_identity_version FROM users
        WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL
        FOR UPDATE`, userID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, nil, ErrUserUnavailable
	}
	if err != nil {
		return e, nil, err
	}

	var country, phone *string
	err = tx.QueryRow(ctx, `SELECT country_code::TEXT, phone_number FROM user_profiles
        WHERE user_id=$1 FOR UPDATE`, userID).Scan(&country, &phone)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return e, nil, err
	}
	if country != nil && phone != nil {
		normalized, _, validationErr := users.ValidateProfile(*country, *phone)
		e.ProfileComplete = validationErr == nil && normalized == "NG"
	}

	var current *string
	var caseCountry, caseIdentity, caseProvider, caseReference, caseLiveness string
	err = tx.QueryRow(ctx, `SELECT status, current_attempt_id::TEXT, country_code::TEXT,
        COALESCE(identity_type,''), COALESCE(provider,''), COALESCE(provider_reference,''), liveness_status
        FROM kyc_cases WHERE user_id=$1 FOR UPDATE`, userID).Scan(&e.Status, &current,
		&caseCountry, &caseIdentity, &caseProvider, &caseReference, &caseLiveness)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, nil, nil
	}
	if err != nil {
		return e, nil, err
	}
	if current == nil {
		return e, nil, nil
	}
	attemptID, err := uuid.Parse(*current)
	if err != nil || attemptID == uuid.Nil {
		return e, nil, ErrReconciliationRequired
	}

	// Check every required fact, not simply kyc_cases.status='approved'.
	// COALESCE makes nullable evidence fail closed.
	var attemptCountry, attemptIdentity, attemptProvider, attemptReference string
	err = tx.QueryRow(ctx, `SELECT environment, account_match_status, country_code::TEXT,
        identity_type, provider, COALESCE(provider_request_id,''),
        COALESCE(status='completed' AND provider_status='completed'
            AND provider_outcome='verified' AND identity_status='verified'
            AND face_match_status='matched' AND liveness_status='passed'
            AND completed_at IS NOT NULL AND completed_at <= NOW()
            AND hosted_url_ciphertext IS NULL, false),
        COALESCE(account_match_identity_version=$3 AND identity_verification_id IS NOT NULL
            AND account_match_checked_at IS NOT NULL AND account_match_checked_at >= completed_at
            AND account_match_checked_at <= NOW(), false)
        FROM kyc_attempts WHERE user_id=$1 AND id=$2 FOR UPDATE`, userID, attemptID, version).Scan(
		&e.Environment, &e.MatchStatus, &attemptCountry, &attemptIdentity, &attemptProvider,
		&attemptReference, &e.EvidenceComplete, &e.MatchCurrent)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, &attemptID, ErrReconciliationRequired
	}
	if err != nil {
		return e, &attemptID, err
	}
	providerID, parseErr := uuid.Parse(attemptReference)
	e.EvidenceComplete = e.EvidenceComplete && caseCountry == "NG" && attemptCountry == caseCountry &&
		caseProvider == "bytid" && attemptProvider == caseProvider && caseReference == attemptReference &&
		parseErr == nil && providerID != uuid.Nil && caseLiveness == "passed" &&
		(caseIdentity == "bvn" || caseIdentity == "nin") && attemptIdentity == caseIdentity
	return e, &attemptID, nil
}

func eligibilityResponse(e eligibilityEvidence, attemptID *uuid.UUID, d eligibilityDecision) *EligibilityResult {
	return &EligibilityResult{AttemptID: attemptID, Status: d.Status, Environment: e.Environment,
		AccountMatchStatus: e.MatchStatus, ProfileComplete: e.ProfileComplete,
		SandboxEligible: d.SandboxEligible, RealMoneyEligible: false, Reason: d.Reason}
}

func (s *SessionService) evaluateEligibility(ctx context.Context, userID uuid.UUID, finalize bool) (*EligibilityResult, error) {
	if s == nil || s.pool == nil {
		return nil, ErrVerificationUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollbackKYCTx(tx)
	e, attemptID, err := readEligibilityLocked(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	d := decideEligibility(e, finalize)
	if d.Status != e.Status {
		if !finalize || attemptID == nil {
			return nil, ErrReconciliationRequired
		}
		tag, err := tx.Exec(ctx, `
    UPDATE kyc_cases
    SET
        status = $3::varchar(30),
        reviewed_at = CASE
            WHEN $3::varchar(30) = 'approved'
            THEN NOW()
            ELSE NULL
        END,
        updated_at = NOW()
    WHERE user_id = $1
        AND current_attempt_id = $2
        AND status = $4::varchar(30)
`,
			userID,
			*attemptID,
			d.Status,
			e.Status,
		)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, ErrReconciliationRequired
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return eligibilityResponse(e, attemptID, d), nil
}

func (s *SessionService) GetEligibility(ctx context.Context, userID uuid.UUID) (*EligibilityResult, error) {
	return s.evaluateEligibility(ctx, userID, false)
}

func (s *SessionService) Finalize(ctx context.Context, userID uuid.UUID) (*EligibilityResult, error) {
	return s.evaluateEligibility(ctx, userID, true)
}

// RequireSandboxFinancialEligibility must be called in the SAME transaction
// as the protected local write, before taking other financial locks. The mode
// must come from trusted server configuration for the financial operation,
// never from an HTTP body. This does not authorize external provider calls:
// workers must independently enforce sandbox-only provider credentials, current
// eligibility and reconciliation at dispatch. No live operations are supported.
func RequireSandboxFinancialEligibility(ctx context.Context, tx pgx.Tx, userID uuid.UUID, operationEnvironment string) error {
	if tx == nil || operationEnvironment != "test" {
		return ErrFinancialEligibilityRequired
	}
	e, _, err := readEligibilityLocked(ctx, tx, userID)
	if err != nil {
		return err
	}
	if !decideEligibility(e, false).SandboxEligible {
		return ErrFinancialEligibilityRequired
	}
	return nil
}
