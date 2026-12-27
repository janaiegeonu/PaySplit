package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHostedExecutionConfig(t *testing.T) {
	for _, v := range []struct {
		a, b, p, c          string
		config, ok, enabled bool
		cap                 int64
	}{
		{"", "", "", "", false, true, false, 0}, {"0", "1", "", "", true, false, false, 0}, {"1", "0", "deduct_provider_fee_sandbox", "", false, false, false, 0}, {"1", "0", "", "", true, false, false, 0}, {"1", "0", "deduct_provider_fee_sandbox", "", true, true, true, 0}, {"1", "1", "deduct_provider_fee_sandbox", "5000", true, true, true, 5000}, {"1", "1", "deduct_provider_fee_sandbox", "100001", true, false, false, 0}, {"yes", "0", "", "", true, false, false, 0},
	} {
		enabled, cap, e := executionConfig(v.a, v.b, v.p, v.c, v.config)
		if (e == nil) != v.ok || enabled != v.enabled || cap != v.cap {
			t.Fatalf("unexpected config: %+v", v)
		}
	}
}
func TestHostedExecutionGateway(t *testing.T) {
	const origin = "https://paysplit.example.com"
	for _, v := range []struct {
		method, path, source, ct string
		enabled                  bool
		want                     int
	}{
		{"POST", "/webhooks/flutterwave", "", "application/json", true, 204}, {"POST", "/webhooks/flutterwave", "", "application/json", false, 404}, {"GET", "/webhooks/flutterwave", "", "", true, 404}, {"POST", "/webhooks/flutterwave?x=1", "", "application/json", true, 404}, {"POST", "/webhooks/flutterwave", origin, "application/json", true, 403}, {"POST", "/webhooks/flutterwave", "", "text/plain", true, 204}, {"POST", "/webhooks/flutterwave", "", "", true, 204}, {"POST", "/webhooks/flutterwave", "", "application/x-www-form-urlencoded", true, 415}, {"POST", "/api/split-executions/manual/confirm", origin, "application/json", true, 404}, {"POST", "/api/admin/payins", origin, "application/json", true, 404}, {"GET", "/api/split-rules", "", "", true, 204},
	} {
		h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, map[string]bool{"*": true}, true, true, v.enabled)
		r := httptest.NewRequest(v.method, v.path, nil)
		if v.source != "" {
			r.Header.Set("Origin", v.source)
		}
		if v.ct != "" {
			r.Header.Set("Content-Type", v.ct)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != v.want {
			t.Fatalf("%s %s got %d want %d", v.method, v.path, w.Code, v.want)
		}
	}
}
