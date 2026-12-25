package brevo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestHTTPSVerification(t *testing.T) {
	s, e := NewHTTPSender("fake-key", "sender@example.com", "PaySplit", "https://paysplit.example.com")
	if e != nil {
		t.Fatal(e)
	}
	s.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.brevo.com/v3/smtp/email" || r.Header.Get("api-key") != "fake-key" || r.Method != "POST" {
			t.Fatal("request incorrect")
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || !strings.Contains(body["textContent"].(string), "https://paysplit.example.com/verify-email.html?token=a%2Bb") {
			t.Fatal("invalid email")
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"messageId":"mock"}`)), Header: make(http.Header)}, nil
	})
	if e = s.SendVerification(context.Background(), "recipient@example.com", "a+b"); e != nil {
		t.Fatal(e)
	}
	s.client.Transport = testTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("private response")), Header: make(http.Header)}, nil
	})
	if e = s.SendVerification(context.Background(), "recipient@example.com", "a+b"); e == nil || strings.Contains(e.Error(), "private") {
		t.Fatal("unsafe error handling")
	}
}
func TestHTTPSConfig(t *testing.T) {
	if _, e := NewHTTPSender("fake-key", "sender@example.com", "PaySplit", "http://example.com"); e == nil {
		t.Fatal("insecure URL accepted")
	}
}
