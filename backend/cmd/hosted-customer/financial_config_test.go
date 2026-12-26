package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFinancialConfigFlag(t *testing.T) {
	for _, v := range []struct {
		raw            string
		kyc, want, err bool
	}{{"", false, false, false}, {"0", true, false, false}, {"1", false, false, true}, {"1", true, true, false}, {"true", true, false, true}} {
		got, e := financialConfigEnabled(v.raw, v.kyc)
		if got != v.want || (e != nil) != v.err {
			t.Fatalf("unexpected flag: %+v", v)
		}
	}
}
func TestHostedFinancialConfigurationGateway(t *testing.T) {
	const origin = "https://paysplit.example.com"
	const id = "12345678-1234-1234-1234-123456789abc"
	for _, v := range []struct {
		method, path, source, content string
		enabled, kyc                  bool
		want                          int
	}{
		{"GET", "/api/salary-account", "", "", true, true, 204},
		{"GET", "/api/salary-account", "", "", false, true, 404},
		{"GET", "/api/salary-account", "", "", true, false, 404},
		{"POST", "/api/salary-account/provision", origin, "application/json", true, true, 204},
		{"POST", "/api/salary-account/provision", "", "application/json", true, true, 403},
		{"POST", "/api/salary-account/provision", origin, "text/plain", true, true, 415},
		{"GET", "/api/beneficiaries/banks", "", "", true, true, 204},
		{"POST", "/api/beneficiaries/resolve", origin, "application/json", true, true, 204},
		{"POST", "/api/beneficiaries", origin, "application/json", true, true, 204},
		{"GET", "/api/beneficiaries/" + id + "/activity", "", "", true, true, 204},
		{"PUT", "/api/beneficiaries/" + id, origin, "application/json", true, true, 204},
		{"POST", "/api/beneficiaries/" + id + "/archive", origin, "application/json", true, true, 204},
		{"POST", "/api/wallets/" + id + "/archive", origin, "application/json", true, true, 204},
		{"GET", "/api/split-rules", "", "", true, true, 204},
		{"POST", "/api/split-rules", origin, "application/json", true, true, 204},
		{"POST", "/api/split-rules/" + id + "/activate", origin, "application/json", true, true, 204},
		{"POST", "/api/split-rules/" + id + "/pause", origin, "application/json", true, true, 204},
		{"POST", "/api/split-rules/" + id + "/delete", origin, "application/json", true, true, 204},
		{"GET", "/api/split-rules/" + id + "/history", "", "", true, true, 204},
		{"POST", "/api/split-executions/manual/confirm", origin, "application/json", true, true, 404},
		{"POST", "/api/split-executions/manual/preview", origin, "application/json", true, true, 404},
		{"POST", "/api/beneficiaries/" + id + "/transfer", origin, "application/json", true, true, 404},
		{"POST", "/api/split-rules/" + id + "/execute", origin, "application/json", true, true, 404},
		{"POST", "/webhooks/flutterwave", origin, "application/json", true, true, 404},
		{"POST", "/api/admin/payins", origin, "application/json", true, true, 404},
		{"POST", "/api/split-rules/not-a-uuid/activate", origin, "application/json", true, true, 404},
		{"POST", "/api/split-rules/" + id + "/activate", "https://evil.example.com", "application/json", true, true, 403},
	} {
		h := gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), http.NotFoundHandler(), map[string]bool{origin: true}, map[string]bool{"*": true}, v.kyc, v.enabled)
		r := httptest.NewRequest(v.method, v.path, nil)
		if v.source != "" {
			r.Header.Set("Origin", v.source)
		}
		if v.content != "" {
			r.Header.Set("Content-Type", v.content)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != v.want {
			t.Fatalf("%s %s: got %d want %d", v.method, v.path, w.Code, v.want)
		}
	}
}
