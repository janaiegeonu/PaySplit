package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNotificationClaimGate(t *testing.T) {
	const origin = "https://paysplit.example.com"
	const path = "/api/notifications/salary:22222222-2222-2222-2222-222222222222/claim"
	h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, map[string]bool{"*": true}, true)
	for _, c := range []struct {
		method, path, source string
		want                 int
	}{{"POST", path, origin, 204}, {"POST", path, "", 403}, {"POST", path, "https://evil.example.com", 403}, {"GET", path, origin, 404}, {"POST", "/api/notifications/salary:invalid/claim", origin, 404}} {
		r := httptest.NewRequest(c.method, c.path, nil)
		if c.source != "" {
			r.Header.Set("Origin", c.source)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s: %d want %d", c.path, w.Code, c.want)
		}
	}
}
func TestHostedSettingsGate(t *testing.T) {
	const origin = "https://paysplit.example.com"
	h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, map[string]bool{"*": true}, true)
	for _, c := range []struct {
		method, path, source string
		want                 int
	}{
		{"GET", "/api/notification-preferences", "", 204}, {"PUT", "/api/notification-preferences", origin, 204}, {"PUT", "/api/notification-preferences", "", 403}, {"PUT", "/api/notification-preferences", "https://evil.example.com", 403},
		{"GET", "/api/email-notification-preferences", "", 204}, {"PUT", "/api/email-notification-preferences", origin, 204}, {"PUT", "/api/email-notification-preferences", "https://evil.example.com", 403},
		{"GET", "/api/account-management", "", 204}, {"PUT", "/api/account-management/name", origin, 204}, {"POST", "/api/account-management/password", origin, 204}, {"POST", "/api/account-management/revoke-sessions", origin, 204}, {"GET", "/api/account-management/closure-review", "", 204}, {"POST", "/api/account-management/closure-review", origin, 204}, {"POST", "/api/account-management/password", "", 403},
		{"POST", "/api/account-management/close", origin, 404}, {"POST", "/api/notifications/read-all", origin, 204}, {"POST", "/api/notifications/read-all", "", 403}, {"DELETE", "/api/account-management", origin, 404}, {"POST", "/api/split-executions/manual/confirm", origin, 404}, {"POST", "/api/admin/payins", origin, 404}, {"POST", "/webhooks/flutterwave", origin, 404},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		if c.source != "" {
			r.Header.Set("Origin", c.source)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s %s: got %d want %d", c.method, c.path, w.Code, c.want)
		}
	}
}
