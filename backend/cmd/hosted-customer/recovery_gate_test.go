package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHostedRecoveryGate(t *testing.T) {
	const origin = "https://paysplit.example.com"
	open, _ := registrationEmails("1", "")
	h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, open)
	for _, c := range []struct {
		method, path, origin, body string
		want                       int
	}{
		{"POST", "/api/auth/recovery/request", origin, `{"email":"new@example.com"}`, 204},
		{"POST", "/api/auth/recovery/reset", origin, `{}`, 204},
		{"GET", "/api/auth/recovery/request", origin, `{}`, 404},
		{"POST", "/api/auth/recovery/reset", "https://evil.example.com", `{}`, 403},
		{"POST", "/api/auth/recovery/request", "", `{"email":"new@example.com"}`, 403},
		{"POST", "/api/auth/recovery/request", origin, `{"email":"new@example.com","Email":"another@example.com"}`, 400},
		{"POST", "/api/admin/recovery/reset", origin, `{}`, 404},
		{"POST", "/api/split-executions/manual/confirm", origin, `{}`, 404},
	} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		r.Header.Set("Origin", c.origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s %s got %d want %d", c.method, c.path, w.Code, c.want)
		}
	}
}
