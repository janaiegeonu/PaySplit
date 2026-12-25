package paystack

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSandboxConfiguration(t *testing.T) {
	for _, key := range []string{"", "sk_live_example", "sk_test_", "sk_test_...", "sk_test_abc*", "sk_test_abc def", "sk_test_abc\n"} {
		if _, err := NewClient(Config{SecretKey: key}); !errors.Is(err, ErrInvalidConfiguration) {
			t.Errorf("accepted invalid key")
		}
	}
	if _, err := NewClient(Config{SecretKey: "sk_test_mock_key"}); err != nil {
		t.Fatal(err)
	}
}

func TestListProviders(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		want      error
		apiStatus int
		hasTest   bool
	}{
		{"valid", 200, `{"status":true,"data":[{"provider_slug":"test-bank","bank_id":24,"bank_name":"Test Bank","id":9}]}`, nil, 0, true},
		{"other provider", 200, `{"status":true,"data":[{"provider_slug":"wema-bank","bank_id":20,"bank_name":"Wema Bank","id":5}]}`, nil, 0, false},
		{"empty", 200, `{"status":true,"data":[]}`, nil, 0, false},
		{"unauthorized", 401, `{"status":false}`, nil, 401, false},
		{"forbidden", 403, `{"status":false}`, nil, 403, false},
		{"provider rejection", 200, `{"status":false}`, nil, 200, false},
		{"redirect", 302, ``, nil, 302, false},
		{"malformed", 200, `not JSON`, ErrInvalidResponse, 0, false},
		{"missing status", 200, `{"data":[]}`, ErrInvalidResponse, 0, false},
		{"missing data", 200, `{"status":true}`, ErrInvalidResponse, 0, false},
		{"null data", 200, `{"status":true,"data":null}`, ErrInvalidResponse, 0, false},
		{"invalid provider", 200, `{"status":true,"data":[{}]}`, ErrInvalidResponse, 0, false},
		{"oversized", 200, strings.Repeat("x", maxResponseBytes+1), ErrInvalidResponse, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewClient(Config{SecretKey: "sk_test_mock_key"})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			c.httpClient.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.String() != baseURL+"/dedicated_account/available_providers" || r.Header.Get("Authorization") != "Bearer sk_test_mock_key" {
					t.Fatal("unexpected outgoing request")
				}
				h := make(http.Header)
				if tc.status == 302 {
					h.Set("Location", "https://example.invalid/")
				}
				return &http.Response{StatusCode: tc.status, Header: h, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})
			providers, err := c.ListProviders(context.Background())
			if tc.apiStatus != 0 {
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.HTTPStatus != tc.apiStatus {
					t.Fatalf("expected API error %d, got %v", tc.apiStatus, err)
				}
			} else if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if HasTestBank(providers) != tc.hasTest {
				t.Fatal("unexpected test bank result")
			}
			if calls != 1 {
				t.Fatalf("expected one request, got %d", calls)
			}
		})
	}
}

func TestTransportErrorIsSanitized(t *testing.T) {
	c, _ := NewClient(Config{SecretKey: "sk_test_mock_key"})
	c.httpClient.Transport = testTransport(func(_ *http.Request) (*http.Response, error) { return nil, errors.New("sensitive upstream detail") })
	_, err := c.ListProviders(context.Background())
	if !errors.Is(err, ErrTransport) || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("transport error not sanitized")
	}
}
