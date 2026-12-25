package kyc

import (
	"github.com/google/uuid"
	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
	"testing"
)

func TestAccountNameMatching(t *testing.T) {
	names := &bytid.VerifiedIdentityNames{FirstName: "ADAEZE", LastName: "OKAFOR"}
	for _, tc := range []struct {
		name, first, last string
		record            *bytid.VerifiedIdentityNames
		want              AccountMatchStatus
	}{
		{"exact", "ADAEZE", "OKAFOR", names, AccountMatchMatched},
		{"case and whitespace", "  Adaeze ", "okafor\t", names, AccountMatchMatched},
		{"different first", "Ada", "Okafor", names, AccountMatchMismatch},
		{"different last", "Adaeze", "Bello", names, AccountMatchMismatch},
		{"swapped", "Okafor", "Adaeze", names, AccountMatchMismatch},
		{"initial", "A", "Okafor", names, AccountMatchMismatch},
		{"punctuation not ignored", "Ada-eze", "Okafor", names, AccountMatchMismatch},
		{"missing registered name", "", "Okafor", names, AccountMatchUnavailable},
		{"missing record", "Adaeze", "Okafor", nil, AccountMatchUnavailable},
		{"missing registry field", "Adaeze", "Okafor", &bytid.VerifiedIdentityNames{FirstName: "Adaeze"}, AccountMatchUnavailable},
		{"multiword whitespace", "Mary   Ann", "Smith", &bytid.VerifiedIdentityNames{FirstName: "MARY ANN", LastName: "SMITH"}, AccountMatchMatched},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := compareAccountNames(tc.first, tc.last, tc.record); got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}

func accountMatchFixture(t *testing.T) (*refreshSnapshot, *bytid.VerificationRequest, uuid.UUID) {
	t.Helper()
	a, r := refreshFixture()
	result, err := deriveRefresh(a, r)
	if err != nil {
		t.Fatal(err)
	}
	a.RefreshResult = result
	identityID := uuid.New()
	r.Verification.ID = identityID.String()
	return a, r, identityID
}

func TestLinkedIdentityValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*refreshSnapshot, *bytid.VerificationRequest)
		valid bool
	}{
		{"valid", func(a *refreshSnapshot, r *bytid.VerificationRequest) {}, true},
		{"abandoned", func(a *refreshSnapshot, r *bytid.VerificationRequest) { a.AttemptStatus = "abandoned" }, false},
		{"wrong reference", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.Reference = "wrong" }, false},
		{"live result", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.Environment = "live" }, false},
		{"missing chosen method", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.IDType = nil }, false},
		{"face unavailable", func(a *refreshSnapshot, r *bytid.VerificationRequest) {
			r.Verification.FaceMatch.Status = "unavailable"
		}, false},
		{"liveness pending", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.Liveness.Status = "pending" }, false},
		{"missing child", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.Verification = nil }, false},
		{"invalid child id", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.Verification.ID = "bad" }, false},
		{"incomplete local checks", func(a *refreshSnapshot, r *bytid.VerificationRequest) { a.IdentityStatus = nil }, false},
		{"missing completion", func(a *refreshSnapshot, r *bytid.VerificationRequest) { r.CompletedAt = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, r, id := accountMatchFixture(t)
			tc.alter(a, r)
			got, err := linkedIdentityID(a, r)
			if tc.valid {
				if err != nil || got != id {
					t.Fatalf("expected linked ID: %v", err)
				}
			} else if err == nil {
				t.Fatal("unexpected acceptance")
			}
		})
	}
}

func TestIdentityRecordCorrelation(t *testing.T) {
	a, _, id := accountMatchFixture(t)
	record := bytid.IdentityRecord{ID: id.String(), Environment: "test", Type: "bvn", Status: "verified"}
	if !matchesIdentityRecord(a, id, &record) {
		t.Fatal("valid record rejected")
	}
	for _, tc := range []struct {
		name  string
		alter func(*bytid.IdentityRecord)
	}{
		{"wrong id", func(r *bytid.IdentityRecord) { r.ID = uuid.New().String() }},
		{"wrong type", func(r *bytid.IdentityRecord) { r.Type = "nin" }},
		{"wrong environment", func(r *bytid.IdentityRecord) { r.Environment = "live" }},
		{"not verified", func(r *bytid.IdentityRecord) { r.Status = "not_found" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyRecord := record
			tc.alter(&copyRecord)
			if matchesIdentityRecord(a, id, &copyRecord) {
				t.Fatal("unexpected acceptance")
			}
		})
	}
}
