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

func TestHostedRecoveryMail(t *testing.T) {
	s, e := NewHTTPSender("fake-key", "sender@example.com", "PaySplit", "https://paysplit.example.com")
	if e != nil {
		t.Fatal(e)
	}
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	calls := 0
	s.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var b struct {
			Subject string              `json:"subject"`
			Text    string              `json:"textContent"`
			To      []map[string]string `json:"to"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.To) != 1 || b.To[0]["email"] != "user@example.com" || r.Header.Get("api-key") != "fake-key" {
			t.Fatal("invalid mail")
		}
		if calls == 1 && !strings.Contains(b.Text, "https://paysplit.example.com/recover.html#token="+token) {
			t.Fatal("invalid link")
		}
		if calls == 2 && strings.Contains(b.Text, token) {
			t.Fatal("unexpected token")
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
	})
	if e = s.SendRecovery(context.Background(), "user@example.com", token, false); e != nil {
		t.Fatal(e)
	}
	if e = s.SendRecovery(context.Background(), "user@example.com", "", true); e != nil {
		t.Fatal(e)
	}
	if s.SendRecovery(context.Background(), "user@example.com", "invalid", false) == nil || calls != 2 {
		t.Fatal("invalid token sent")
	}
}
