package emailprefs

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	for _, v := range []struct {
		body  string
		valid bool
	}{
		{`{"salaryReceived":true,"walletReceipts":false,"allocationAlerts":true,"monthlySummary":false}`, true},
		{`{"salaryReceived":true}`, false}, {`{"salaryReceived":true,"walletReceipts":false,"allocationAlerts":true,"monthlySummary":null}`, false},
		{`{"salaryReceived":true,"walletReceipts":false,"allocationAlerts":true,"monthlySummary":false,"welcome":false}`, false},
		{`{"salaryReceived":true,"walletReceipts":false,"allocationAlerts":true,"monthlySummary":false} {}`, false},
	} {
		r := httptest.NewRequest("PUT", "/", strings.NewReader(v.body))
		_, e := decode(httptest.NewRecorder(), r)
		if (e == nil) != v.valid {
			t.Fatal(v.body, e)
		}
	}
}
func TestOrigin(t *testing.T) {
	for _, v := range []struct {
		origin, site string
		ok           bool
	}{{"http://localhost:5173", "same-origin", true}, {"https://evil.example", "cross-site", false}, {"", "", false}, {"http://localhost:5173", "cross-site", false}} {
		r := httptest.NewRequest("PUT", "/", nil)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", v.origin)
		r.Header.Set("Sec-Fetch-Site", v.site)
		if mutationAllowed(r) != v.ok {
			t.Fatal(v)
		}
	}
}
