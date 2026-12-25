package bytid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

const testVerificationID = "9a2e7c41-5b3d-4f8e-a6c0-1d2b3e4f5a6b"

// newTestClient creates a client connected to
// a simulated local Bytid HTTP server.
func newTestClient(
	t *testing.T,
	handler http.HandlerFunc,
) *Client {

	t.Helper()

	server := httptest.NewServer(handler)

	t.Cleanup(server.Close)

	return &Client{
		baseURL:     server.URL,
		apiKey:      "uvk_test_mock_testing_key",
		environment: "test",
		httpClient:  server.Client(),
	}
}

func TestNewClient(t *testing.T) {

	config := Config{
		Environment: "sandbox",
		BaseURL:     officialBaseURL,
		APIKey:      "uvk_test_example_mock_key",
	}

	client, err := NewClient(config)

	if err != nil || client == nil {
		t.Fatalf(
			"Failed to create sandbox client: %v",
			err,
		)
	}

	config.APIKey = "uvk_live_example"

	_, err = NewClient(config)

	if !errors.Is(err, ErrInvalidConfiguration) {
		t.Fatal("Live credentials should be rejected")
	}

	config.APIKey = "uvk_test_abc...xyz"

	_, err = NewClient(config)

	if !errors.Is(err, ErrInvalidConfiguration) {
		t.Fatal("Masked credentials should be rejected")
	}

	config.APIKey = "uvk_test_example_mock_key"
	config.BaseURL = "https://example.com"

	_, err = NewClient(config)

	if !errors.Is(err, ErrInvalidConfiguration) {
		t.Fatal("Untrusted API host should be rejected")
	}
}

func TestCreateVerification(t *testing.T) {

	client := newTestClient(
		t,
		func(w http.ResponseWriter, r *http.Request) {

			if r.Method != http.MethodPost {
				t.Errorf(
					"Unexpected method: %s",
					r.Method,
				)
			}

			if r.URL.Path != "/kyc/requests" {
				t.Errorf(
					"Unexpected path: %s",
					r.URL.Path,
				)
			}

			if r.Header.Get("Authorization") !=
				"Bearer uvk_test_mock_testing_key" {

				t.Error("Missing or invalid API key")
			}

			var input CreateVerificationInput

			if err := json.NewDecoder(
				r.Body,
			).Decode(&input); err != nil {

				t.Error("Could not decode request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}

			if len(input.IDTypes) != 1 ||
				input.IDTypes[0] != "bvn" {

				t.Error("Expected BVN verification")
			}

			w.Header().Set(
				"Content-Type",
				"application/json",
			)

			fmt.Fprintf(w, `{
				"success": true,
				"data": {
					"id": "%s",
					"reference": "paysplit-test-001",
					"environment": "test",
					"status": "pending",
					"outcome": null,
					"id_types": ["bvn"],
					"url": "https://example.com/kyc/test#token"
				},
				"request_id": "req_test_001"
			}`, testVerificationID)
		},
	)

	result, err := client.CreateVerification(
		context.Background(),
		CreateVerificationInput{
			Reference: "paysplit-test-001",
			IDTypes:   []string{"bvn"},
		},
	)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if result.ID != testVerificationID {
		t.Error("Unexpected verification ID")
	}

	if result.Status != "pending" {
		t.Error("Expected pending verification")
	}

	if result.URL == "" {
		t.Error("Expected hosted verification URL")
	}
}

func TestGetVerification(t *testing.T) {

	client := newTestClient(
		t,
		func(w http.ResponseWriter, r *http.Request) {

			if r.Method != http.MethodGet ||
				r.URL.Path != "/kyc/requests/"+testVerificationID {

				t.Error("Unexpected verification request")
			}

			fmt.Fprintf(w, `{
				"success": true,
				"data": {
					"id": "%s",
					"reference": "paysplit-test-001",
					"environment": "test",
					"status": "completed",
					"outcome": "verified",
					"id_type": "bvn",
					"verification": {
						"status": "verified",
						"face_match": {
							"status": "matched",
							"score": 92,
							"liveness": "passed"
						}
					},
					"liveness": {
						"status": "passed",
						"score": 97
					}
				}
			}`, testVerificationID)
		},
	)

	result, err := client.GetVerification(
		context.Background(),
		testVerificationID,
	)

	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if result.Status != "completed" {
		t.Error("Expected completed verification")
	}

	if result.Outcome == nil ||
		*result.Outcome != "verified" {

		t.Error("Expected verified outcome")
	}

	if result.Liveness == nil ||
		result.Liveness.Status != "passed" {

		t.Error("Expected passed liveness")
	}

	if result.Verification == nil ||
		result.Verification.FaceMatch == nil ||
		result.Verification.FaceMatch.Status != "matched" {

		t.Error("Expected successful facial matching")
	}
}

func TestAPIError(t *testing.T) {

	client := newTestClient(
		t,
		func(w http.ResponseWriter, r *http.Request) {

			w.WriteHeader(http.StatusUnauthorized)

			fmt.Fprint(w, `{
				"success": false,
				"error": {
					"code": "invalid_api_key"
				},
				"request_id": "req_error_001"
			}`)
		},
	)

	_, err := client.GetVerification(
		context.Background(),
		testVerificationID,
	)

	var apiErr *APIError

	if !errors.As(err, &apiErr) {
		t.Fatalf("Expected APIError, got %v", err)
	}

	if apiErr.HTTPStatus != 401 {
		t.Error("Expected HTTP 401")
	}

	if apiErr.Code != "invalid_api_key" {
		t.Error("Unexpected provider error code")
	}
}

func TestRejectLiveResponse(t *testing.T) {

	client := newTestClient(
		t,
		func(w http.ResponseWriter, r *http.Request) {

			fmt.Fprintf(w, `{
				"success": true,
				"data": {
					"id": "%s",
					"reference": "paysplit-test-001",
					"environment": "live",
					"status": "completed"
				}
			}`, testVerificationID)
		},
	)

	_, err := client.GetVerification(
		context.Background(),
		testVerificationID,
	)

	if !errors.Is(err, ErrUnexpectedEnvironment) {
		t.Fatalf(
			"Expected environment rejection, got %v",
			err,
		)
	}
}
