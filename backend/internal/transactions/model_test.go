package transactions

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const owner = "11111111-1111-1111-1111-111111111111"
const id = "22222222-2222-2222-2222-222222222222"

func ptr(s string) *string { return &s }
func record() Record {
	now := time.Now()
	return Record{ID: id, Reference: "=unsafe", Type: "wallet_allocation", Status: "succeeded", Amount: 3000000, Currency: "NGN", Provider: ptr("local_sandbox"), Environment: ptr("sandbox"), CompletedAt: &now, JournalID: ptr(id), JournalStatus: ptr("posted"), PostedAt: &now, Destination: ptr("@unsafe")}
}
func TestFilters(t *testing.T) {
	for _, s := range []string{"limit=0", "limit=101", "offset=-1", "type=no", "status=no", "q=%20", "limit=1&limit=2", "walletId=no", "from=2026-02-30", "from=2026-12-23&to=2026-12-22", "bad=1", "from=2026-12-22&to=2026-12-21"} {
		q, _ := url.ParseQuery(s)
		if _, e := parseFilter(q, false); e == nil {
			t.Fatal("accepted", s)
		}
	}
	f, e := parseFilter(url.Values{"from": {"2026-12-22"}, "to": {"2026-12-22"}}, true)
	if e != nil || f.From.UTC().Format(time.RFC3339) != "2026-12-21T23:00:00Z" || f.Until.Sub(*f.From) != 24*time.Hour {
		t.Fatal(f, e)
	}
	if _, e = parseFilter(url.Values{"from": {"2024-01-01"}, "to": {"2026-12-22"}}, true); e == nil {
		t.Fatal("unbounded range")
	}
}
func TestStatementReconciliation(t *testing.T) {
	f, _ := parseFilter(url.Values{"from": {"2026-12-01"}, "to": {"2026-12-31"}}, true)
	s := Statement{Opening: "100000", Rows: []Movement{{"=danger", "admin_test_payin", time.Now(), 0, 30000000}, {"internal", "wallet_allocation", time.Now(), 3000000, 3000000}}}
	var b bytes.Buffer
	if e := writeStatement(&b, s, f); e != nil {
		t.Fatal(e)
	}
	r := csv.NewReader(&b)
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	if rows[len(rows)-1][1] != "30100000" || rows[len(rows)-2][1] != "33000000" || rows[len(rows)-3][1] != "3000000" || rows[6][1] != "'=danger" {
		t.Fatal(rows)
	}
}
func TestReceiptEligibility(t *testing.T) {
	for _, status := range []string{"pending", "failed", "reversed", "requires_reconciliation"} {
		r := record()
		r.Status = status
		if r.prepare() != nil || r.ReceiptAvailable {
			t.Fatal(status)
		}
	}
	r := record()
	r.prepare()
	if !r.ReceiptAvailable {
		t.Fatal("posted receipt denied")
	}
	var b bytes.Buffer
	if e := writeReceipt(&b, r); e != nil || !strings.Contains(b.String(), "'=unsafe") || !strings.Contains(b.String(), "'@unsafe") {
		t.Fatal(b.String(), e)
	}
	r.Environment = ptr("live")
	r.prepare()
	if r.ReceiptAvailable || r.Simulated {
		t.Fatal("live mislabeled")
	}
	r = record()
	r.JournalStatus = ptr("draft")
	r.prepare()
	if r.ReceiptAvailable {
		t.Fatal("draft receipt")
	}
}

type mockStore struct {
	r      Record
	calls  int
	filter Filter
	wrong  bool
}

func (s *mockStore) List(_ context.Context, u string, f Filter) ([]Record, error) {
	s.calls++
	s.filter = f
	if u != owner {
		return nil, ErrNotFound
	}
	return []Record{s.r, s.r}, nil
}
func (s *mockStore) Get(_ context.Context, u, tid string) (Record, error) {
	s.calls++
	if u != owner || tid != id || s.wrong {
		return Record{}, ErrNotFound
	}
	return s.r, nil
}
func (s *mockStore) Statement(_ context.Context, u string, f Filter) (Statement, error) {
	s.calls++
	return Statement{Opening: "0"}, nil
}
func TestReadOnlyHandlers(t *testing.T) {
	s := &mockStore{r: record()}
	h := NewHandler(s, func(r *http.Request) (string, bool) {
		return r.Header.Get("X-Test-Owner"), r.Header.Get("X-Test-Owner") != ""
	})
	call := func(path string, auth bool, fn http.HandlerFunc) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if auth {
			r.Header.Set("X-Test-Owner", owner)
		}
		w := httptest.NewRecorder()
		fn(w, r)
		return w
	}
	if w := call("/", false, h.List); w.Code != 401 || s.calls != 0 {
		t.Fatal(w.Code)
	}
	if w := call("/?limit=1", true, h.List); w.Code != 200 || !strings.Contains(w.Body.String(), `"hasMore":true`) {
		t.Fatal(w.Body.String())
	}
	w := call("/", true, func(w http.ResponseWriter, r *http.Request) { h.Receipt(w, r, id) })
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), ".csv") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code, w.Body.String())
	}
	s.wrong = true
	w = call("/", true, func(w http.ResponseWriter, r *http.Request) { h.Get(w, r, id) })
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	w = call("/?from=2026-12-01&to=2026-12-31", true, h.Statement)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Closing balance kobo,0") {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call("/?limit=0", true, h.List)
	var errBody map[string]string
	if w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &errBody) != nil {
		t.Fatal(w.Code)
	}
}
