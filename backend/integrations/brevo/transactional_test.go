package brevo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type txTransport func(*http.Request) (*http.Response, error)

func (t txTransport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func TestTransactionalHTML(t *testing.T) {
	s, err := NewHTTPSender("test-key", "sender@example.com", "PaySplit", "https://paysplit.example.com")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.client.Transport = txTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://api.brevo.com/v3/smtp/email" || r.Method != "POST" || r.Header.Get("api-key") != "test-key" {
			t.Fatal("invalid API request")
		}
		var b struct {
			To      []map[string]string `json:"to"`
			HTML    string              `json:"htmlContent"`
			Text    string              `json:"textContent"`
			Subject string              `json:"subject"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.To) != 1 || b.To[0]["email"] != "tester@example.com" || b.HTML != "<p>Receipt</p>" || b.Text != "" || b.Subject != "Receipt" {
			t.Fatal("invalid payload")
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"messageId":"test-receipt"}`))}, nil
	})
	if err = s.SendTransactionalHTML(context.Background(), "tester@example.com", "Receipt", "<p>Receipt</p>"); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"tester@example.com,other@example.com", "Bad <tester@example.com>", "tester@example.com\r\nBCC: other@example.com"} {
		if s.SendTransactionalHTML(context.Background(), r, "Receipt", "<p>Receipt</p>") == nil {
			t.Fatal("invalid recipient accepted")
		}
	}
	if calls != 1 {
		t.Fatal("unexpected outbound request")
	}
}
func TestTransactionalAmbiguousResults(t *testing.T) {
	s, _ := NewHTTPSender("test-key", "sender@example.com", "PaySplit", "https://paysplit.example.com")
	for _, tc := range []struct {
		code int
		body string
		err  error
	}{{201, `{}`, nil}, {429, `{}`, nil}, {500, `{}`, nil}, {0, "", errors.New("timeout")}} {
		calls := 0
		s.client.Transport = txTransport(func(*http.Request) (*http.Response, error) {
			calls++
			if tc.err != nil {
				return nil, tc.err
			}
			return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		if s.SendTransactionalHTML(context.Background(), "tester@example.com", "Receipt", "<p>Receipt</p>") == nil || calls != 1 {
			t.Fatal("ambiguous result accepted or retried")
		}
	}
}
