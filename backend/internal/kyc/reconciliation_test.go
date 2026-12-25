package kyc

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
)

func refreshFixture() (*refreshSnapshot, *bytid.VerificationRequest) {
	id := uuid.New()
	providerID := uuid.New().String()
	identity, outcome := "bvn", "verified"
	completed := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	a := &refreshSnapshot{
		RefreshResult: RefreshResult{AttemptID: id, Status: StatusInProgress, AttemptStatus: "pending", Environment: "test", ProviderStatus: "pending", LivenessStatus: LivenessPending},
		Reference:     "paysplit-kyc-" + id.String(), Identity: IdentityBVN, ProviderID: providerID,
		CaseRef: providerID, Provider: "bytid", CaseProvider: "bytid", CaseIdentity: identity,
	}
	r := &bytid.VerificationRequest{
		ID: providerID, Reference: a.Reference, Environment: "test", Status: "completed", Outcome: &outcome,
		IDTypes: []string{identity}, IDType: &identity, CompletedAt: &completed,
		Verification: &bytid.IdentityResult{Status: "verified", FaceMatch: &bytid.FaceMatchResult{Status: "matched"}},
		Liveness:     &bytid.LivenessResult{Status: "passed"},
	}
	return a, r
}

func TestRefreshSuccessfulProviderRequiresReview(t *testing.T) {
	a, r := refreshFixture()
	got, err := deriveRefresh(a, r)
	if err != nil || got.Status != StatusPendingReview || got.AttemptStatus != "completed" || got.LivenessStatus != LivenessPassed || !isRefreshValue(got.FaceMatchStatus, "matched") || got.CompletedAt == nil {
		t.Fatalf("expected completed provider result awaiting review; got %+v, err=%v", got, err)
	}
}

func TestRefreshIntermediateProgress(t *testing.T) {
	a, r := refreshFixture()
	r.Status, r.Outcome, r.CompletedAt = "in_progress", nil, nil
	r.Liveness.Status = "pending"
	r.Verification.FaceMatch.Status = "unavailable"
	got, err := deriveRefresh(a, r)
	if err != nil || got.Status != StatusInProgress || got.AttemptStatus != "pending" || got.LivenessStatus != LivenessPending {
		t.Fatalf("expected pending attempt with ongoing provider state; got %+v, err=%v", got, err)
	}
}

func TestRefreshFailedFaceMatch(t *testing.T) {
	a, r := refreshFixture()
	outcome := "face_mismatch"
	r.Outcome = &outcome
	r.Verification.FaceMatch.Status = "not_matched"
	got, err := deriveRefresh(a, r)
	if err != nil || got.Status != StatusActionRequired || got.AttemptStatus != "completed" {
		t.Fatalf("expected action required; got %+v, err=%v", got, err)
	}
}

func TestRefreshUnknownOutcomeNeverApproves(t *testing.T) {
	a, r := refreshFixture()
	outcome := "unexpected_value"
	r.Outcome = &outcome
	got, err := deriveRefresh(a, r)
	if err != nil || got.Status != StatusPendingReview || !isRefreshValue(got.ProviderOutcome, "unknown") {
		t.Fatalf("expected manual review; got %+v, err=%v", got, err)
	}
}

func TestRefreshExpired(t *testing.T) {
	a, r := refreshFixture()
	r.Status, r.Outcome, r.CompletedAt = "expired", nil, nil
	r.Verification, r.Liveness, r.IDType = nil, nil, nil
	got, err := deriveRefresh(a, r)
	if err != nil || got.Status != StatusActionRequired || got.AttemptStatus != "expired" {
		t.Fatalf("expected expired attempt; got %+v, err=%v", got, err)
	}
}

func TestRefreshRejectsInvalidResponse(t *testing.T) {
	cases := []struct {
		name   string
		change func(*refreshSnapshot, *bytid.VerificationRequest)
	}{
		{"live environment", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.Environment = "live" }},
		{"wrong provider ID", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.ID = uuid.New().String() }},
		{"wrong reference", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.Reference = "wrong" }},
		{"wrong identity", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.IDTypes = []string{"nin"} }},
		{"wrong chosen identity", func(a *refreshSnapshot, r *bytid.VerificationRequest) { v := "nin"; r.IDType = &v }},
		{"mismatched case reference", func(a *refreshSnapshot, r *bytid.VerificationRequest) { a.CaseRef = "wrong" }},
		{"missing completion", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.CompletedAt = nil }},
		{"unknown status", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.Status = "mystery" }},
		{"regressed liveness", func(a *refreshSnapshot, r *bytid.VerificationRequest) {
			a.LivenessStatus = LivenessPassed
			r.Status, r.Outcome, r.CompletedAt = "in_progress", nil, nil
			r.Liveness.Status = "pending"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, r := refreshFixture()
			tc.change(a, r)
			if _, err := deriveRefresh(a, r); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}

func TestRefreshIncompleteVerifiedResultNeverApproves(t *testing.T) {
	a, r := refreshFixture()
	r.Liveness = nil
	r.Verification.FaceMatch = nil
	got, err := deriveRefresh(a, r)
	if err != nil || got.Status != StatusPendingReview || got.LivenessStatus == LivenessPassed || got.FaceMatchStatus != nil {
		t.Fatalf("incomplete verified result must remain in review; got %+v, err=%v", got, err)
	}
}
