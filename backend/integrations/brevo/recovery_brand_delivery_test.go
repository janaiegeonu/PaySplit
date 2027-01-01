package brevo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type brandedRecoveryTransport func(*http.Request) (*http.Response, error)

func (f brandedRecoveryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestBrandedRecoveryDeliveryContract(t *testing.T) {
	s, err := NewHTTPSender("fake-key", "sender@example.com", "PaySplit", "https://paysplit.example.com")
	if err != nil {
		t.Fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	calls := 0
	s.client.Transport = brandedRecoveryTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var b map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		var body string
		if err := json.Unmarshal(b["htmlContent"], &body); err != nil {
			t.Fatal("missing HTML content")
		}
		if _, ok := b["textContent"]; ok {
			t.Fatal("unexpected plain text transport")
		}
		if _, ok := b["templateId"]; ok {
			t.Fatal("unexpected provider template")
		}
		for _, marker := range []string{"ACCOUNT SECURITY", "<table", "style=", "#087c78", "Pay<span"} {
			if !strings.Contains(body, marker) {
				t.Fatal("missing branding", marker)
			}
		}
		if calls == 1 && (!strings.Contains(body, "#token="+token) || !strings.Contains(body, "15 minutes")) {
			t.Fatal("reset link or expiry missing")
		}
		if calls == 2 && strings.Contains(body, "#token=") {
			t.Fatal("token in changed notice")
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
	})
	if err := s.SendRecovery(context.Background(), "user@example.com", token, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SendRecovery(context.Background(), "user@example.com", "", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SendRecovery(context.Background(), "user@example.com", "invalid", false); err == nil || calls != 2 {
		t.Fatal("invalid token accepted")
	}
}
