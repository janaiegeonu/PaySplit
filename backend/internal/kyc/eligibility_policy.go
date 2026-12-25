package kyc

// eligibilityEvidence is populated only by trusted database reads.
// No client-supplied status can enter this decision.
type eligibilityEvidence struct {
	ProfileComplete  bool
	Status           string
	Environment      string
	MatchStatus      string
	EvidenceComplete bool
	MatchCurrent     bool
}

type eligibilityDecision struct {
	Status          string
	Reason          string
	SandboxEligible bool
}

// decideEligibility is deliberately sandbox-only. Finalization is a separate
// operation from reading eligibility; a GET never grants approval.
func decideEligibility(e eligibilityEvidence, finalize bool) eligibilityDecision {
	d := eligibilityDecision{Status: e.Status}
	switch {
	case !e.ProfileComplete:
		d.Reason = "profile_incomplete"
	case e.Environment != "test":
		d.Reason = "sandbox_verification_required"
	case !e.EvidenceComplete:
		d.Reason = "verification_incomplete"
	case !e.MatchCurrent || e.MatchStatus == "not_checked":
		d.Reason = "account_match_required"
	case e.MatchStatus == "mismatch":
		d.Reason = "account_name_mismatch"
		if finalize && e.Status == "pending_review" {
			d.Status = "action_required"
		}
	case e.MatchStatus != "matched":
		d.Reason = "account_match_unavailable"
	case e.Status == "approved":
		d.SandboxEligible, d.Reason = true, "sandbox_eligible"
	case e.Status == "pending_review":
		d.Reason = "finalization_required"
		if finalize {
			d.Status, d.Reason, d.SandboxEligible = "approved", "sandbox_eligible", true
		}
	default:
		d.Reason = "kyc_not_approved"
	}
	return d
}
