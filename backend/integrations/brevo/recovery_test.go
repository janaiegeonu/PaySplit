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
	s.client.Transport = txTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var b struct {
			Subject string              `json:"subject"`
			HTML    string              `json:"htmlContent"`
			Text    string              `json:"textContent"`
			To      []map[string]string `json:"to"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.To) != 1 || b.To[0]["email"] != "user@example.com" || r.Header.Get("api-key") != "fake-key" {
			t.Fatal("invalid mail")
		}
		if b.Text != "" || !strings.Contains(b.HTML, "ACCOUNT SECURITY") || !strings.Contains(b.HTML, "#087c78") {
			t.Fatal("expected branded HTML body only")
		}
		if strings.Contains(b.HTML, "display:none") || strings.Contains(b.HTML, "A confident payday") || strings.Count(b.HTML, "href=") != 1 || strings.Contains(b.HTML, "<img") {
			t.Fatal("unexpected promotional markup or extra links")
		}
		if calls == 1 && (!strings.Contains(b.HTML, `href="https://paysplit.example.com/recover.html#token=`+token+`"`) || !strings.Contains(b.HTML, "15 minutes") || !strings.Contains(b.HTML, "once")) {
			t.Fatal("invalid link")
		}
		if calls == 2 && (strings.Contains(b.HTML, token) || strings.Contains(b.HTML, "#token=") || !strings.Contains(b.HTML, "Previous sessions have been signed out")) {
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
