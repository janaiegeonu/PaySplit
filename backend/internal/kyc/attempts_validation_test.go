package kyc

import (
	"testing"

	"github.com/google/uuid"
	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
)

func TestHostedAttemptURLValidation(t *testing.T) {
	id := uuid.MustParse("d113f431-67e0-4bda-b52b-36b0ac989dc8")
	other := "00066479-bb4a-46da-aa87-eaa0eb5132bd"
	path := "/kyc/" + id.String()
	tests := []struct {
		name, link string
		valid      bool
	}{
		{"documented host", "https://verify.elasto.ng" + path + "#mock-token", true},
		{"Bytid root domain", "https://bytid.com" + path + "#mock-token", true},
		{"Bytid lookalike domain", "https://bytid.com.example.com" + path + "#mock-token", false},

		{"Bytid host", "https://www.bytid.com" + path + "#mock-token", true},
		{"HTTP", "http://verify.elasto.ng" + path + "#mock-token", false},
		{"lookalike domain", "https://verify.elasto.ng.example.com" + path + "#mock-token", false},
		{"userinfo", "https://verify.elasto.ng@example.com" + path + "#mock-token", false},
		{"nonstandard port", "https://verify.elasto.ng:8080" + path + "#mock-token", false},
		{"wrong path", "https://verify.elasto.ng/other/" + id.String() + "#mock-token", false},
		{"wrong session", "https://verify.elasto.ng/kyc/" + other + "#mock-token", false},
		{"missing token", "https://verify.elasto.ng" + path, false},
		{"empty", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := hostedURLMatchesProvider(tc.link, id); got != tc.valid {
				t.Fatalf("valid = %t, want %t", got, tc.valid)
			}
		})
	}
}

func TestHostedAttemptResponseCorrelation(t *testing.T) {
	attempt := &reservation{Reference: "paysplit-kyc-test", Type: IdentityBVN}
	good := bytid.VerificationRequest{Reference: attempt.Reference, Environment: "test", Status: "pending", IDTypes: []string{"bvn"}}
	if !matchesCreation(&good, attempt) {
		t.Fatal("expected matching sandbox response")
	}
	tests := []struct {
		name   string
		modify func(*bytid.VerificationRequest)
	}{
		{"live", func(r *bytid.VerificationRequest) { r.Environment = "live" }},
		{"wrong reference", func(r *bytid.VerificationRequest) { r.Reference = "another-reference" }},
		{"wrong method", func(r *bytid.VerificationRequest) { r.IDTypes = []string{"nin"} }},
		{"multiple methods", func(r *bytid.VerificationRequest) { r.IDTypes = []string{"bvn", "nin"} }},
		{"completed", func(r *bytid.VerificationRequest) { r.Status = "completed" }},
		{"missing methods", func(r *bytid.VerificationRequest) { r.IDTypes = nil }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			candidate := good
			tc.modify(&candidate)
			if matchesCreation(&candidate, attempt) {
				t.Fatal("unexpected matching response")
			}
		})
	}
	if matchesCreation(nil, attempt) || matchesCreation(&good, nil) {
		t.Fatal("nil inputs must be rejected")
	}
}
