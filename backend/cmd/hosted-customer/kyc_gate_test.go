package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHostedKYCFeatureFlag(t *testing.T) {
	for _, c := range []struct {
		raw       string
		on, valid bool
	}{{"", false, true}, {"0", false, true}, {"1", true, true}, {"true", false, false}} {
		on, e := hostedKYCEnabled(c.raw)
		if on != c.on || (e == nil) != c.valid {
			t.Fatal(c.raw, on, e)
		}
	}
}
func TestHostedKYCRouteIsolation(t *testing.T) {
	const origin = "https://paysplit.example.com"
	for _, enabled := range []bool{false, true} {
		h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, map[string]bool{"*": true}, enabled)
		for _, c := range []struct {
			method, path, origin string
			want                 int
		}{{"GET", "/api/kyc/status", "", 204}, {"GET", "/api/kyc/eligibility", "", 204}, {"POST", "/api/kyc/start", origin, 204}, {"POST", "/api/kyc/refresh", origin, 204}, {"POST", "/api/kyc/match-identity", origin, 204}, {"POST", "/api/kyc/finalize", origin, 204}, {"POST", "/api/kyc/start", "https://evil.example.com", 403}, {"POST", "/api/kyc/start", "", 403}, {"GET", "/api/kyc/start", origin, 404}, {"POST", "/api/kyc/eligibility", origin, 404}, {"POST", "/api/kyc/approve", origin, 404}, {"POST", "/api/admin/payins", origin, 404}, {"POST", "/webhooks/flutterwave", origin, 404}, {"POST", "/api/split-executions/manual/confirm", origin, 404}} {
			r := httptest.NewRequest(c.method, c.path, nil)
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			want := c.want
			if !enabled {
				want = 404
			}
			if w.Code != want {
				t.Fatalf("enabled=%t %s %s: got %d want %d", enabled, c.method, c.path, w.Code, want)
			}
		}
	}
}
