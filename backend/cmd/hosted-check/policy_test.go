package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestURI(t *testing.T) {
	good := "postgresql://fake:fake%40pass@ep-example.us-east-2.aws.neon.tech/paysplit_assessment?sslmode=require&channel_binding=require"
	got, e := normalizeURI(good)
	if e != nil || !strings.HasSuffix(got, "?sslmode=verify-full") || !strings.Contains(got, "fake%40pass") {
		t.Fatal("valid direct URI rejected")
	}
	for _, bad := range []string{strings.Replace(good, "ep-example.", "ep-example-pooler.", 1), strings.Replace(good, "paysplit_assessment", "neondb", 1), strings.Replace(good, "ep-example.us-east-2.aws.neon.tech", "localhost", 1), good + "&host=evil.example", good + "&sslmode=disable", strings.Replace(good, "fake:fake%40pass@", "", 1), ""} {
		if _, e := normalizeURI(bad); e == nil {
			t.Fatal("unsafe URI accepted")
		}
	}
}
func TestRoutes(t *testing.T) {
	calls := 0
	h := hostedHandler(func(context.Context) error { calls++; return nil })
	for _, c := range []struct {
		method, path string
		want         int
	}{{"GET", "/health", 200}, {"GET", "/ready", 200}, {"POST", "/ready", 405}, {"GET", "/ready?secret=x", 400}, {"GET", "/admin/", 404}, {"POST", "/webhooks/flutterwave", 404}, {"POST", "/api/auth/login", 404}, {"GET", "/", 404}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
		if w.Code != c.want {
			t.Fatalf("%s: %d", c.path, w.Code)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cache policy")
		}
	}
	if calls != 1 {
		t.Fatal("unexpected database checks")
	}
}
func TestFailureIsGeneric(t *testing.T) {
	h := hostedHandler(func(context.Context) error { return errors.New("private fake credential") })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("database error leaked")
	}
}
func TestPort(t *testing.T) {
	for _, v := range []string{"0", "65536", "bad"} {
		if _, e := listenPort(v); e == nil {
			t.Fatal("invalid port accepted")
		}
	}
	if v, e := listenPort(""); e != nil || v != "10000" {
		t.Fatal("default port")
	}
}
