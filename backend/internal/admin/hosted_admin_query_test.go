package admin

import (
	"net/http/httptest"
	"testing"
)

func TestHostedSalaryReceiptFilters(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/admin/salary-payments?q=example&status=confirmed&from=2026-12-01&to=2026-12-31&limit=20", nil)
	q, e := parseQuery(r, "salary-payments", "")
	if e != nil || q.Search != "example" || q.Status != "confirmed" || q.DateFrom != "2026-12-01" || q.DateTo != "2026-12-31" {
		t.Fatalf("unexpected query: %+v %v", q, e)
	}
	for _, s := range []string{"status=unknown", "from=2026-13-01", "from=2026-12-31&to=2026-12-01", "status=confirmed&status=failed", "q=one&q=two", "from=2026-1-1"} {
		if _, e := parseQuery(httptest.NewRequest("GET", "/api/admin/salary-payments?"+s, nil), "salary-payments", ""); e == nil {
			t.Errorf("accepted %s", s)
		}
	}
	if _, e := parseQuery(httptest.NewRequest("GET", "/api/admin/users?status=confirmed", nil), "users", ""); e == nil {
		t.Fatal("accepted receipt filter on users")
	}
}
