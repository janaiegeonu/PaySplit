package kyc

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
)

// RefreshResult contains only non-sensitive verification metadata.
// A verified provider outcome is NOT PaySplit approval.
type RefreshResult struct {
	AttemptID       uuid.UUID      `json:"attemptId"`
	Status          Status         `json:"status"`
	AttemptStatus   string         `json:"attemptStatus"`
	Environment     string         `json:"environment"`
	ProviderStatus  string         `json:"providerStatus"`
	ProviderOutcome *string        `json:"providerOutcome"`
	IdentityStatus  *string        `json:"identityStatus"`
	FaceMatchStatus *string        `json:"faceMatchStatus"`
	LivenessStatus  LivenessStatus `json:"livenessStatus"`
	CompletedAt     *time.Time     `json:"completedAt"`
}

var ErrNoVerificationSession = errors.New("No current verification session exists")

type refreshSnapshot struct {
	RefreshResult
	Reference    string
	Identity     IdentityType
	ProviderID   string
	CaseRef      string
	Provider     string
	CaseProvider string
	CaseIdentity string
	UpdatedAt    time.Time
}

// Read only the authenticated user's current attempt, never a caller-supplied ID.
func (s *SessionService) readRefreshSnapshot(ctx context.Context, userID uuid.UUID) (*refreshSnapshot, error) {
	var a refreshSnapshot
	err := s.pool.QueryRow(ctx, `
		SELECT a.id, k.status, a.status, a.environment,
		       COALESCE(a.provider_status, ''), a.provider_outcome,
		       a.identity_status, a.face_match_status, a.liveness_status,
		       a.completed_at, a.reference, a.identity_type,
		       COALESCE(a.provider_request_id, ''), COALESCE(k.provider_reference, ''),
		       a.provider, COALESCE(k.provider, ''), COALESCE(k.identity_type, ''), a.updated_at
		FROM users u
		JOIN kyc_cases k ON k.user_id = u.id
		JOIN kyc_attempts a ON a.user_id = k.user_id AND a.id = k.current_attempt_id
		WHERE u.id = $1 AND u.account_status = 'active' AND u.email_verified_at IS NOT NULL`, userID).Scan(
		&a.AttemptID, &a.Status, &a.AttemptStatus, &a.Environment,
		&a.ProviderStatus, &a.ProviderOutcome, &a.IdentityStatus, &a.FaceMatchStatus,
		&a.LivenessStatus, &a.CompletedAt, &a.Reference, &a.Identity,
		&a.ProviderID, &a.CaseRef, &a.Provider, &a.CaseProvider, &a.CaseIdentity, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoVerificationSession
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// Correlate even successful provider responses with the stored attempt.
func matchesRefresh(a *refreshSnapshot, r *bytid.VerificationRequest) bool {
	if a == nil || r == nil || a.Environment != "test" || r.Environment != a.Environment ||
		a.Provider != "bytid" || a.CaseProvider != a.Provider || a.CaseRef != a.ProviderID ||
		a.CaseIdentity != string(a.Identity) || r.Reference != a.Reference ||
		len(r.IDTypes) != 1 || r.IDTypes[0] != string(a.Identity) {
		return false
	}
	if a.Identity != IdentityBVN && a.Identity != IdentityNIN {
		return false
	}
	id, err := uuid.Parse(a.ProviderID)
	returned, returnedErr := uuid.Parse(r.ID)
	if err != nil || returnedErr != nil || id == uuid.Nil || id != returned {
		return false
	}
	return r.IDType == nil || *r.IDType == string(a.Identity)
}

func knownRefreshValue(value string, allowed ...string) *string {
	for _, item := range allowed {
		if value == item {
			v := item
			return &v
		}
	}
	return nil
}

func isRefreshValue(value *string, expected string) bool {
	return value != nil && *value == expected
}

// deriveRefresh is deliberately fail-closed: it never produces approved.
// The provider's final success is only a candidate for account-holder review.
func deriveRefresh(a *refreshSnapshot, r *bytid.VerificationRequest) (RefreshResult, error) {
	if !matchesRefresh(a, r) {
		return RefreshResult{}, ErrReconciliationRequired
	}
	result := a.RefreshResult
	result.Status = StatusInProgress
	result.ProviderStatus = r.Status
	result.ProviderOutcome = nil
	result.CompletedAt = nil
	result.IdentityStatus = nil
	result.FaceMatchStatus = nil
	result.LivenessStatus = LivenessNotStarted
	if r.Verification != nil {
		result.IdentityStatus = knownRefreshValue(r.Verification.Status, "verified", "not_found", "failed", "error", "pending")
		if r.Verification.FaceMatch != nil {
			result.FaceMatchStatus = knownRefreshValue(r.Verification.FaceMatch.Status, "matched", "not_matched", "unavailable")
		}
	}
	if r.Liveness != nil {
		switch r.Liveness.Status {
		case "pending", "in_progress":
			result.LivenessStatus = LivenessPending
		case "passed":
			result.LivenessStatus = LivenessPassed
		case "failed", "expired":
			result.LivenessStatus = LivenessFailed
		}
	}
	switch r.Status {
	case "pending", "in_progress":
		if r.Outcome != nil || r.CompletedAt != nil {
			return RefreshResult{}, ErrReconciliationRequired
		}
		result.AttemptStatus = "pending" // local lifecycle is separate from provider status
		// Never regress established progress on an older provider observation.
		if a.ProviderStatus == "in_progress" && r.Status == "pending" {
			return a.RefreshResult, nil
		}
		if a.LivenessStatus == LivenessPassed && result.LivenessStatus != LivenessPassed {
			return RefreshResult{}, ErrReconciliationRequired
		}
		if isRefreshValue(a.IdentityStatus, "verified") && !isRefreshValue(result.IdentityStatus, "verified") {
			return RefreshResult{}, ErrReconciliationRequired
		}
		if isRefreshValue(a.FaceMatchStatus, "matched") && !isRefreshValue(result.FaceMatchStatus, "matched") {
			return RefreshResult{}, ErrReconciliationRequired
		}
		if result.LivenessStatus == LivenessNotStarted && a.LivenessStatus == LivenessPending {
			result.LivenessStatus = LivenessPending
		}
	case "completed":
		if r.CompletedAt == nil || r.Outcome == nil || strings.TrimSpace(*r.Outcome) == "" {
			return RefreshResult{}, ErrReconciliationRequired
		}
		completed, err := time.Parse(time.RFC3339Nano, *r.CompletedAt)
		if err != nil || completed.IsZero() || completed.After(time.Now().Add(5*time.Minute)) {
			return RefreshResult{}, ErrReconciliationRequired
		}
		result.CompletedAt = &completed
		result.AttemptStatus = "completed"
		result.ProviderOutcome = knownRefreshValue(*r.Outcome, "verified", "face_mismatch", "face_unavailable", "not_found", "liveness_failed", "error", "document_rejected", "document_mismatch")
		result.Status = StatusPendingReview
		if result.ProviderOutcome == nil {
			unknown := "unknown"
			result.ProviderOutcome = &unknown
		} else {
			switch *result.ProviderOutcome {
			case "face_mismatch", "face_unavailable", "not_found", "liveness_failed", "document_rejected", "document_mismatch":
				result.Status = StatusActionRequired
			}
		}
		// An incomplete or inconsistent "verified" result remains pending review.
		// No code here may grant approval or financial access.
	case "expired":
		result.AttemptStatus = "expired"
		result.Status = StatusActionRequired
	default:
		return RefreshResult{}, ErrReconciliationRequired
	}
	return result, nil
}

// Refresh retrieves results from Bytid and atomically updates the current case.
// The external read occurs outside the transaction. A compare-and-set prevents
// a stale response from overwriting a newer refresh or superseded attempt.
func (s *SessionService) Refresh(ctx context.Context, userID uuid.UUID) (*RefreshResult, error) {
	if s == nil || s.pool == nil || s.provider == nil {
		return nil, ErrVerificationUnavailable
	}
	if userID == uuid.Nil {
		return nil, ErrUserUnavailable
	}
	a, err := s.readRefreshSnapshot(ctx, userID)
	if err != nil {
		return nil, err
	}
	if a.Environment != "test" || a.Provider != "bytid" || a.CaseProvider != a.Provider ||
		a.CaseRef != a.ProviderID || a.CaseIdentity != string(a.Identity) {
		return nil, ErrReconciliationRequired
	}
	if a.AttemptStatus == "completed" || a.AttemptStatus == "expired" {
		return &a.RefreshResult, nil // idempotent terminal result; no provider mutation
	}
	if a.AttemptStatus != "pending" || a.Status != StatusInProgress || a.ProviderID == "" {
		return nil, ErrReconciliationRequired
	}
	remote, err := s.provider.GetVerification(ctx, a.ProviderID)
	if err != nil {
		logCreationError(a.AttemptID, "Provider refresh failed", err)
		return nil, ErrVerificationUnavailable
	}
	result, err := deriveRefresh(a, remote)
	if err != nil {
		logCreationError(a.AttemptID, "Refresh response rejected", err)
		return nil, err
	}
	// Lock the case before updating its attempt, consistent with session creation.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollbackKYCTx(tx)
	var currentStatus Status
	err = tx.QueryRow(ctx, `
		SELECT k.status FROM kyc_cases k JOIN users u ON u.id = k.user_id
		WHERE k.user_id = $1 AND k.current_attempt_id = $2
		  AND k.provider = 'bytid' AND k.provider_reference = $3
		  AND k.identity_type = $4 AND u.account_status = 'active'
		  AND u.email_verified_at IS NOT NULL
		FOR UPDATE OF k`, userID, a.AttemptID, a.ProviderID, string(a.Identity)).Scan(&currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrReconciliationRequired
	}
	if err != nil {
		return nil, err
	}
	if currentStatus != StatusInProgress {
		return nil, ErrReconciliationRequired
	}
	terminal := result.AttemptStatus == "completed" || result.AttemptStatus == "expired"
	tag, err := tx.Exec(ctx, `
		UPDATE kyc_attempts SET
		  status = $4, provider_status = $5, provider_outcome = $6,
		  identity_status = $7, face_match_status = $8, liveness_status = $9,
		  completed_at = $10,
		  hosted_url_ciphertext = CASE WHEN $11::boolean THEN NULL ELSE hosted_url_ciphertext END,
		  last_checked_at = NOW(), updated_at = NOW()
		WHERE user_id = $1 AND id = $2 AND provider_request_id = $3
		  AND status = 'pending' AND environment = 'test' AND provider = 'bytid'
		  AND updated_at = $12`, userID, a.AttemptID, a.ProviderID,
		result.AttemptStatus, result.ProviderStatus, result.ProviderOutcome,
		result.IdentityStatus, result.FaceMatchStatus, string(result.LivenessStatus),
		result.CompletedAt, terminal, a.UpdatedAt)
	if err != nil {
		logCreationError(a.AttemptID, "Refresh attempt persistence failed", err)
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, ErrReconciliationRequired
	}
	tag, err = tx.Exec(ctx, `
		UPDATE kyc_cases SET status = $3, liveness_status = $4, updated_at = NOW()
		WHERE user_id = $1 AND current_attempt_id = $2 AND status = 'in_progress'`,
		userID, a.AttemptID, string(result.Status), string(result.LivenessStatus))
	if err != nil {
		logCreationError(a.AttemptID, "Refresh case persistence failed", err)
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, ErrReconciliationRequired
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &result, nil
}
