package bytid

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestIdentityRecordRetrieval(t *testing.T) {
	const id = "9a2e7c41-5b3d-4f8e-a6c0-1d2b3e4f5a6b"
	for _, tc := range []struct {
		name, returnedID, environment, kind, status string
		wantErr                                     error
	}{
		{"valid", id, "test", "bvn", "verified", nil},
		{"wrong id", "a3b1773f-fc19-42ef-8248-8c9aefdc5878", "test", "bvn", "verified", ErrInvalidProviderResponse},
		{"live", id, "live", "bvn", "verified", ErrUnexpectedEnvironment},
		{"wrong type", id, "test", "passport", "verified", ErrInvalidProviderResponse},
		{"not verified", id, "test", "bvn", "failed", ErrInvalidProviderResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/verifications/"+id {
					t.Error("unexpected request")
				}
				if r.Header.Get("Authorization") != "Bearer uvk_test_mock_testing_key" {
					t.Error("missing test authorization")
				}
				fmt.Fprintf(w, `{"success":true,"data":{"id":%q,"environment":%q,"type":%q,"status":%q,"data":{"first_name":"ADAEZE","last_name":"OKAFOR","id_number":"ignored","photo":"ignored"}}}`, tc.returnedID, tc.environment, tc.kind, tc.status)
			})
			result, err := c.GetIdentityRecord(context.Background(), id)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && (result == nil || result.Names == nil || result.Names.FirstName != "ADAEZE" || result.Names.LastName != "OKAFOR") {
				t.Fatal("expected decoded names")
			}
		})
	}
}
