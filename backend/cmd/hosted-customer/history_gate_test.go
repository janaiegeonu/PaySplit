package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHistoryGate(t *testing.T) {
	const origin = "https://paysplit.example.com"
	const id = "12345678-1234-1234-1234-123456789012"
	h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, map[string]bool{"owner@example.com": true})
	for _, p := range []string{"/api/transactions", "/api/transactions/" + id, "/api/transactions/" + id + "/receipt", "/api/statements", "/api/salary-payments", "/api/split-executions", "/api/split-executions/" + id, "/api/notifications", "/api/salary-schedule"} {
		for _, method := range []string{"GET", "POST", "DELETE"} {
			r := httptest.NewRequest(method, p, nil)
			r.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			want := 404
			if method == "GET" {
				want = 204
			}
			if w.Code != want {
				t.Fatalf("%s %s: %d", method, p, w.Code)
			}
		}
	}
	for _, p := range []string{"/api/admin/users", "/api/salary-account", "/api/split-executions/manual/confirm", "/api/transactions/invalid", "/api/transactions/" + id + "/receipt/extra", "/api/notifications/read-all", "/webhooks/flutterwave"} {
		if routeAllowed("GET", p) || routeAllowed("POST", p) {
			t.Fatalf("unexpected route: %s", p)
		}
	}
	for _, o := range []string{"", "https://evil.example.com", origin} {
		r := httptest.NewRequest("PUT", "/api/salary-schedule", nil)
		if o != "" {
			r.Header.Set("Origin", o)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 403
		if o == origin {
			want = 204
		}
		if w.Code != want {
			t.Fatalf("schedule origin: %d", w.Code)
		}
	}
}
