package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGate(t *testing.T) {
	const origin = "https://paysplit.example.com"
	emails, _ := allowedEmails("owner@example.com")
	h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, emails)
	for _, c := range []struct {
		method, path, origin, body string
		want                       int
	}{
		{"POST", "/api/auth/register", origin, `{"email":"owner@example.com"}`, 204},
		{"POST", "/api/auth/login", origin, `{"email":"other@example.com"}`, 403},
		{"POST", "/api/auth/login", origin, `{"email":"owner@example.com","Email":"other@example.com"}`, 400},
		{"POST", "/api/auth/login", "https://evil.example.com", `{"email":"owner@example.com"}`, 403},
		{"POST", "/api/auth/login", "", `{"email":"owner@example.com"}`, 403},
		{"POST", "/api/admin/payins", origin, "", 404},
		{"POST", "/webhooks/flutterwave", origin, "", 404},
		{"POST", "/api/split-executions/manual/confirm", origin, "", 404},
		{"GET", "/api/auth/me", "", "", 204},
		{"GET", "/api/auth/verify-email?token=test", "", "", 204},
		{"POST", "/api/auth/verify-email/confirm", origin, "", 204},
		{"GET", "/api/wallets", "", "", 204},
		{"POST", "/api/wallets/12345678-1234-1234-1234-123456789012/archive", origin, "", 404},
	} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s %s: got %d want %d", c.method, c.path, w.Code, c.want)
		}
		if w.Header().Get("Vercel-CDN-Cache-Control") != "no-store" {
			t.Fatal("cache policy missing")
		}
	}
}
func TestOrigins(t *testing.T) {
	for _, s := range []string{"http://example.com", "https://example.com/", "https://x:y@example.com", "https://example.com/path", "https://example.com?x=y"} {
		if _, e := httpsOrigin(s); e == nil {
			t.Fatal("invalid origin accepted")
		}
	}
	if _, e := httpsOrigin("https://paysplit.vercel.app"); e != nil {
		t.Fatal(e)
	}
}
func TestRateLimit(t *testing.T) {
	l := &limiter{}
	now := time.Now()
	for i := 0; i < 15; i++ {
		if !l.allow(now) {
			t.Fatal("early limit")
		}
	}
	if l.allow(now) || !l.allow(now.Add(time.Minute)) {
		t.Fatal("bad rate limit")
	}
}
