package bytid

// CreateVerificationInput represents the information
// required to initiate a hosted verification session.
type CreateVerificationInput struct {
	Reference     string   `json:"reference"`
	IDTypes       []string `json:"id_types"`
	CustomerName  string   `json:"customer_name,omitempty"`
	CustomerEmail string   `json:"customer_email,omitempty"`
	RedirectURL   string   `json:"redirect_url,omitempty"`
}

// VerificationRequest represents a hosted KYC session.
//
// Sensitive raw identity records are intentionally
// excluded from this structure.
type VerificationRequest struct {
	ID           string          `json:"id"`
	Reference    string          `json:"reference"`
	Environment  string          `json:"environment"`
	Status       string          `json:"status"`
	Outcome      *string         `json:"outcome"`
	IDTypes      []string        `json:"id_types"`
	IDType       *string         `json:"id_type"`
	MaskedID     *string         `json:"id_number"`
	Verification *IdentityResult `json:"verification"`
	Liveness     *LivenessResult `json:"liveness"`
	URL          string          `json:"url"`
	ExpiresAt    string          `json:"expires_at"`
	CompletedAt  *string         `json:"completed_at"`
}

// IdentityResult represents the identity lookup
// and facial matching outcome.
type IdentityResult struct {
	ID        string           `json:"id"`
	Status    string           `json:"status"`
	FaceMatch *FaceMatchResult `json:"face_match"`
}

// FaceMatchResult represents biometric matching.
type FaceMatchResult struct {
	Status   string   `json:"status"`
	Score    *float64 `json:"score"`
	Liveness string   `json:"liveness"`
}

// LivenessResult represents the provider's
// liveness verification outcome.
type LivenessResult struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Score    *float64 `json:"score"`
	Attempts int      `json:"attempts"`
}
