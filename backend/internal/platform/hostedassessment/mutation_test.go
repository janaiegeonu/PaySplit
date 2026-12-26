package hostedassessment

import (
	"net/http/httptest"
	"testing"
)

func TestHostedMutation(t *testing.T) {
	const origin = "https://paysplit.example.com"
	for _, c := range []struct {
		source, media, site string
		want                bool
	}{{origin, "application/json", "same-origin", true}, {origin, "application/json; charset=utf-8", "", true}, {"", "application/json", "", false}, {"http://localhost:5173", "application/json", "", false}, {"https://evil.example.com", "application/json", "", false}, {origin, "text/plain", "", false}, {origin, "application/json", "cross-site", false}} {
		r := httptest.NewRequest("PUT", "/api/account-management/name", nil)
		r.Header.Set("Origin", c.source)
		r.Header.Set("Content-Type", c.media)
		r.Header.Set("Sec-Fetch-Site", c.site)
		if SameOriginJSON(r, origin) != c.want {
			t.Fatal(c)
		}
	}
	r := httptest.NewRequest("PUT", "/", nil)
	r.Header.Add("Origin", origin)
	r.Header.Add("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	if SameOriginJSON(r, origin) {
		t.Fatal("duplicate origins accepted")
	}
	for _, v := range []string{"http://paysplit.example.com", "https://paysplit.example.com/", "https://paysplit.example.com?", "https://paysplit.example.com#x", "https://a@paysplit.example.com", "https://paysplit.example.com:443", "*"} {
		if ValidOrigin(v) {
			t.Fatal(v)
		}
	}
}
