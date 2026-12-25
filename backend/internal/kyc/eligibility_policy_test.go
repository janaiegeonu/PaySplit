package kyc

import "testing"

func TestEligibilityPolicy(t *testing.T) {
	valid := eligibilityEvidence{ProfileComplete: true, Status: "pending_review", Environment: "test", MatchStatus: "matched", EvidenceComplete: true, MatchCurrent: true}
	cases := []struct {
		name           string
		change         func(*eligibilityEvidence)
		finalize       bool
		status, reason string
		eligible       bool
	}{
		{"read does not approve", nil, false, "pending_review", "finalization_required", false},
		{"finalize matched sandbox", nil, true, "approved", "sandbox_eligible", true},
		{"read approved sandbox", func(e *eligibilityEvidence) { e.Status = "approved" }, false, "approved", "sandbox_eligible", true},
		{"repeat finalization", func(e *eligibilityEvidence) { e.Status = "approved" }, true, "approved", "sandbox_eligible", true},
		{"missing profile", func(e *eligibilityEvidence) { e.ProfileComplete = false }, true, "pending_review", "profile_incomplete", false},
		{"reject live", func(e *eligibilityEvidence) { e.Environment = "live" }, true, "pending_review", "sandbox_verification_required", false},
		{"missing verification evidence", func(e *eligibilityEvidence) { e.EvidenceComplete = false }, true, "pending_review", "verification_incomplete", false},
		{"old matching evidence", func(e *eligibilityEvidence) { e.MatchCurrent = false }, true, "pending_review", "account_match_required", false},
		{"approved but stale evidence", func(e *eligibilityEvidence) { e.Status = "approved"; e.MatchCurrent = false }, false, "approved", "account_match_required", false},
		{"not checked", func(e *eligibilityEvidence) { e.MatchStatus = "not_checked" }, true, "pending_review", "account_match_required", false},
		{"mismatch read", func(e *eligibilityEvidence) { e.MatchStatus = "mismatch" }, false, "pending_review", "account_name_mismatch", false},
		{"mismatch finalize", func(e *eligibilityEvidence) { e.MatchStatus = "mismatch" }, true, "action_required", "account_name_mismatch", false},
		{"unavailable", func(e *eligibilityEvidence) { e.MatchStatus = "unavailable" }, true, "pending_review", "account_match_unavailable", false},
		{"reverification required", func(e *eligibilityEvidence) { e.Status = "reverification_required" }, true, "reverification_required", "kyc_not_approved", false},
		{"abandoned cannot approve", func(e *eligibilityEvidence) { e.Status = "action_required"; e.EvidenceComplete = false }, true, "action_required", "verification_incomplete", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := valid
			if tc.change != nil {
				tc.change(&e)
			}
			got := decideEligibility(e, tc.finalize)
			if got.Status != tc.status || got.Reason != tc.reason || got.SandboxEligible != tc.eligible {
				t.Fatalf("got %+v; want status=%s reason=%s eligible=%t", got, tc.status, tc.reason, tc.eligible)
			}
		})
	}
}
