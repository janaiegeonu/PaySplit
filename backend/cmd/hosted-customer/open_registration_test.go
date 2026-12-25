package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRegistrationMode(t *testing.T) {
	for _, mode := range []string{"", "0", "wrong"} {
		if _, e := registrationEmails(mode, ""); e == nil {
			t.Fatal("empty list or invalid mode accepted")
		}
	}
	if _, e := registrationEmails("0", "*"); e == nil {
		t.Fatal("wildcard accepted in restricted mode")
	}
	restricted, e := registrationEmails("0", "owner@example.com")
	if e != nil || !emailPermitted(restricted, "OWNER@example.com") || emailPermitted(restricted, "guest@example.com") {
		t.Fatal("restricted mode changed")
	}
	open, e := registrationEmails("1", "")
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"guest@example.com", " GUEST@example.com "} {
		if !emailPermitted(open, s) {
			t.Fatal("valid email rejected")
		}
	}
	for _, s := range []string{"", "*", "invalid", "Guest <guest@example.com>", "guest@example.com,owner@example.com"} {
		if emailPermitted(open, s) {
			t.Fatal("invalid email accepted")
		}
	}
}
func TestOpenRegistrationGate(t *testing.T) {
	const origin = "https://paysplit.example.com"
	open, _ := registrationEmails("1", "")
	h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, open)
	for _, c := range []struct {
		path, origin, body string
		want               int
	}{
		{"/api/auth/register", origin, `{"email":"new@example.com"}`, 204},
		{"/api/auth/login", origin, `{"email":"new@example.com"}`, 204},
		{"/api/auth/resend-verification", origin, `{"email":"new@example.com"}`, 204},
		{"/api/auth/login", origin, `{"email":"invalid"}`, 403},
		{"/api/auth/login", origin, `{"email":"new@example.com","Email":"other@example.com"}`, 400},
		{"/api/auth/register", "https://evil.example.com", `{"email":"new@example.com"}`, 403},
		{"/api/admin/payins", origin, `{}`, 404},
		{"/webhooks/flutterwave", origin, `{}`, 404},
		{"/api/split-executions/manual/confirm", origin, `{}`, 404},
	} {
		r := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", c.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s got %d want %d", c.path, w.Code, c.want)
		}
	}
}
func TestPublicMailBudget(t *testing.T) {
	var b mailBudget
	now := time.Now()
	for i := 0; i < 50; i++ {
		if !b.allow(now) {
			t.Fatal("early limit")
		}
	}
	if b.allow(now) || !b.allow(now.Add(24*time.Hour)) {
		t.Fatal("budget did not enforce limit or reset")
	}
}
