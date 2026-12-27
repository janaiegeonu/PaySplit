package admin

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReconcileInput(t *testing.T) {
	const id = "12345678-1234-4234-8234-123456789abc"
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"runId":"` + id + `","confirm":true}`, true},
		{`{"runId":"` + id + `","confirm":false}`, false},
		{`{"runId":"` + id + `","confirm":true,"amountKobo":20000000}`, false},
		{`{"runId":"` + id + `","confirm":true,"chargeId":10695477}`, false},
		{`{"runId":"invalid","confirm":true}`, false},
		{`{"runId":"` + id + `","confirm":true} {}`, false},
	} {
		r := httptest.NewRequest("POST", "/api/admin/flutterwave/payins/reconcile", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		_, err := parseReconcile(httptest.NewRecorder(), r)
		if (err == nil) != tc.ok {
			t.Fatalf("unexpected validation result: %v", err)
		}
	}
}
