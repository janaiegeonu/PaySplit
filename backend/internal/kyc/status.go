package kyc

// Status represents the overall identity verification status.
type Status string

const (
	StatusNotStarted             Status = "not_started"
	StatusInProgress             Status = "in_progress"
	StatusPendingReview          Status = "pending_review"
	StatusActionRequired         Status = "action_required"
	StatusApproved               Status = "approved"
	StatusRejected               Status = "rejected"
	StatusReverificationRequired Status = "reverification_required"
)

// LivenessStatus represents the separate biometric
// verification stage.
type LivenessStatus string

const (
	LivenessNotStarted  LivenessStatus = "not_started"
	LivenessPending     LivenessStatus = "pending"
	LivenessPassed      LivenessStatus = "passed"
	LivenessFailed      LivenessStatus = "failed"
	LivenessNotRequired LivenessStatus = "not_required"
)

// IdentityType represents an accepted identity method.
type IdentityType string

const (
	IdentityBVN        IdentityType = "bvn"
	IdentityNIN        IdentityType = "nin"
	IdentityPassport   IdentityType = "passport"
	IdentityNationalID IdentityType = "national_id"
	IdentityOther      IdentityType = "other"
)
