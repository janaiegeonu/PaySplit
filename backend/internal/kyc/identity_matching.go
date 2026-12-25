package kyc

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
)

// An optional capability keeps existing HostedProvider mocks compatible.
// The real *bytid.Client implements this interface.
type identityRecordProvider interface {
	GetIdentityRecord(context.Context, string) (*bytid.IdentityRecord, error)
}

type AccountMatchStatus string

const (
	AccountMatchNotChecked  AccountMatchStatus = "not_checked"
	AccountMatchMatched     AccountMatchStatus = "matched"
	AccountMatchMismatch    AccountMatchStatus = "mismatch"
	AccountMatchUnavailable AccountMatchStatus = "unavailable"
)

var ErrIdentityMatchNotReady = errors.New("A successfully reconciled verification is required before account-holder matching")

// AccountMatchResult contains decisions only, never registry names or ID numbers.
// This stage intentionally cannot grant KYC approval or financial access.
type AccountMatchResult struct {
	AttemptID          uuid.UUID          `json:"attemptId"`
	Status             Status             `json:"status"`
	Environment        string             `json:"environment"`
	AccountMatchStatus AccountMatchStatus `json:"accountMatchStatus"`
	CheckedAt          time.Time          `json:"checkedAt"`
	RealMoneyEligible  bool               `json:"realMoneyEligible"`
}

func normalizeAccountName(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// Match explicit first and last name fields, not a full-name substring.
// Keep punctuation significant; ambiguity requires review rather than guessing.
func compareAccountNames(first, last string, names *bytid.VerifiedIdentityNames) AccountMatchStatus {
	first, last = normalizeAccountName(first), normalizeAccountName(last)
	if names == nil || first == "" || last == "" {
		return AccountMatchUnavailable
	}
	verifiedFirst, verifiedLast := normalizeAccountName(names.FirstName), normalizeAccountName(names.LastName)
	if verifiedFirst == "" || verifiedLast == "" {
		return AccountMatchUnavailable
	}
	if strings.EqualFold(first, verifiedFirst) && strings.EqualFold(last, verifiedLast) {
		return AccountMatchMatched
	}
	return AccountMatchMismatch
}

func accountMatchReady(a *refreshSnapshot) bool {
	return a != nil && a.Status == StatusPendingReview && a.AttemptStatus == "completed" &&
		a.Environment == "test" && a.Provider == "bytid" && a.CaseProvider == "bytid" &&
		a.ProviderID != "" && a.CaseRef == a.ProviderID && a.CaseIdentity == string(a.Identity) &&
		(a.Identity == IdentityBVN || a.Identity == IdentityNIN) &&
		a.ProviderStatus == "completed" && isRefreshValue(a.ProviderOutcome, "verified") &&
		isRefreshValue(a.IdentityStatus, "verified") && isRefreshValue(a.FaceMatchStatus, "matched") &&
		a.LivenessStatus == LivenessPassed && a.CompletedAt != nil && !a.CompletedAt.IsZero()
}

// Obtain the child identity ID ONLY from the authenticated hosted response.
func linkedIdentityID(a *refreshSnapshot, r *bytid.VerificationRequest) (uuid.UUID, error) {
	if !accountMatchReady(a) || !matchesRefresh(a, r) || r.Status != "completed" ||
		!isRefreshValue(r.Outcome, "verified") || r.IDType == nil || *r.IDType != string(a.Identity) ||
		r.CompletedAt == nil || r.Verification == nil || r.Verification.Status != "verified" ||
		r.Verification.FaceMatch == nil || r.Verification.FaceMatch.Status != "matched" ||
		r.Liveness == nil || r.Liveness.Status != "passed" {
		return uuid.Nil, ErrReconciliationRequired
	}
	completed, err := time.Parse(time.RFC3339Nano, *r.CompletedAt)
	// Postgres stores timestamps at microsecond resolution.
	if err != nil || completed.IsZero() || completed.Sub(*a.CompletedAt) >= time.Microsecond || a.CompletedAt.Sub(completed) >= time.Microsecond {
		return uuid.Nil, ErrReconciliationRequired
	}
	id, err := uuid.Parse(r.Verification.ID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrReconciliationRequired
	}
	return id, nil
}

func matchesIdentityRecord(a *refreshSnapshot, expected uuid.UUID, record *bytid.IdentityRecord) bool {
	if a == nil || record == nil || expected == uuid.Nil || a.Environment != "test" ||
		record.Environment != a.Environment || record.Type != string(a.Identity) || record.Status != "verified" {
		return false
	}
	id, err := uuid.Parse(record.ID)
	return err == nil && id == expected
}

// MatchIdentity compares the registered account names with the record linked to
// its current successful hosted session. Provider reads occur outside DB locks.
func (s *SessionService) MatchIdentity(ctx context.Context, userID uuid.UUID) (*AccountMatchResult, error) {
	if s == nil || s.pool == nil || s.provider == nil {
		return nil, ErrVerificationUnavailable
	}
	if userID == uuid.Nil {
		return nil, ErrUserUnavailable
	}
	reader, ok := s.provider.(identityRecordProvider)
	if !ok {
		return nil, ErrVerificationUnavailable
	}
	a, err := s.readRefreshSnapshot(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !accountMatchReady(a) {
		return nil, ErrIdentityMatchNotReady
	}
	var first, last string
	var identityVersion int64
	err = s.pool.QueryRow(ctx, `SELECT first_name, last_name, kyc_identity_version FROM users
        WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL`, userID).Scan(&first, &last, &identityVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserUnavailable
	}
	if err != nil {
		return nil, err
	}
	hosted, err := s.provider.GetVerification(ctx, a.ProviderID)
	if err != nil {
		logCreationError(a.AttemptID, "Account matching hosted retrieval failed", err)
		return nil, ErrVerificationUnavailable
	}
	identityID, err := linkedIdentityID(a, hosted)
	if err != nil {
		return nil, err
	}
	record, err := reader.GetIdentityRecord(ctx, identityID.String())
	if err != nil {
		logCreationError(a.AttemptID, "Account matching identity retrieval failed", err)
		return nil, ErrVerificationUnavailable
	}
	if !matchesIdentityRecord(a, identityID, record) {
		return nil, ErrReconciliationRequired
	}
	match := compareAccountNames(first, last, record.Names)
	// Never store or return the registry names themselves.

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollbackKYCTx(tx)
	// Same user -> case -> attempt lock order as creation.
	var currentFirst, currentLast string
	var currentVersion int64
	err = tx.QueryRow(ctx, `SELECT first_name, last_name, kyc_identity_version FROM users
        WHERE id=$1 AND account_status='active' AND email_verified_at IS NOT NULL FOR UPDATE`, userID).Scan(&currentFirst, &currentLast, &currentVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserUnavailable
	}
	if err != nil {
		return nil, err
	}
	if currentFirst != first || currentLast != last || currentVersion != identityVersion {
		return nil, ErrReconciliationRequired
	}
	var currentStatus Status
	err = tx.QueryRow(ctx, `SELECT status FROM kyc_cases
        WHERE user_id=$1 AND current_attempt_id=$2 AND provider='bytid'
        AND provider_reference=$3 AND identity_type=$4 AND country_code='NG'
        AND liveness_status='passed' FOR UPDATE`, userID, a.AttemptID, a.ProviderID, string(a.Identity)).Scan(&currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrReconciliationRequired
	}
	if err != nil {
		return nil, err
	}
	if currentStatus != StatusPendingReview {
		return nil, ErrReconciliationRequired
	}
	// Persist only the child provider UUID, comparison result and timestamp.
	// The updated_at comparison rejects stale concurrent observations.
	var checkedAt time.Time
	err = tx.QueryRow(ctx, `UPDATE kyc_attempts SET
        identity_verification_id=$4, account_match_status=$5,
        account_match_checked_at=NOW(), account_match_identity_version=$8, updated_at=NOW()
        WHERE user_id=$1 AND id=$2 AND provider_request_id=$3
        AND status='completed' AND provider='bytid' AND environment='test'
        AND country_code='NG' AND identity_type=$7
        AND provider_status='completed' AND provider_outcome='verified'
        AND identity_status='verified' AND face_match_status='matched' AND liveness_status='passed'
        AND updated_at=$6 AND hosted_url_ciphertext IS NULL
        AND (identity_verification_id IS NULL OR identity_verification_id=$4)
        RETURNING account_match_checked_at`, userID, a.AttemptID, a.ProviderID, identityID, string(match), a.UpdatedAt, string(a.Identity), identityVersion).Scan(&checkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrReconciliationRequired
	}
	if err != nil {
		logCreationError(a.AttemptID, "Account matching persistence failed", err)
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	log.Printf("[KYC] Account matching recorded: attempt=%s result=%s environment=test", a.AttemptID, match)
	return &AccountMatchResult{AttemptID: a.AttemptID, Status: StatusPendingReview, Environment: "test", AccountMatchStatus: match, CheckedAt: checkedAt, RealMoneyEligible: false}, nil
}
