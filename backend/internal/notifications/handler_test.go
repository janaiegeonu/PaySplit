package notifications

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const user = "11111111-1111-1111-1111-111111111111"
const event = "salary:22222222-2222-2222-2222-222222222222"

type mock struct {
	p      Preferences
	calls  int
	filter Filter
}

func (m *mock) List(_ context.Context, u string, f Filter) (Page, error) {
	m.calls++
	m.filter = f
	return Page{UnreadCount: 2}, nil
}
func (m *mock) Preferences(context.Context, string) (Preferences, error) { m.calls++; return m.p, nil }
func (m *mock) UpdatePreferences(_ context.Context, u string, p Preferences) (Preferences, error) {
	m.calls++
	m.p = p
	return p, nil
}
func (m *mock) MarkRead(_ context.Context, u, id string) (time.Time, error) {
	m.calls++
	if u != user || id != event {
		return time.Time{}, ErrNotFound
	}
	return time.Unix(123, 0).UTC(), nil
}
func (m *mock) MarkAllRead(context.Context, string) (int64, error) { m.calls++; return 2, nil }

type claimMock struct {
	mock
	claimed bool
}

func (m *claimMock) Claim(_ context.Context, u, id string) (bool, error) {
	if u != user || id != event || m.claimed {
		return false, nil
	}
	m.claimed = true
	return true, nil
}
func TestNotificationClaim(t *testing.T) {
	m := &claimMock{}
	h := NewHandler(m, func(r *http.Request) (string, bool) { return user, r.Header.Get("X-Test-Auth") == "yes" })
	run := func(id, body string, auth bool, status int, want string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if auth {
			r.Header.Set("X-Test-Auth", "yes")
		}
		w := httptest.NewRecorder()
		h.Claim(w, r, id)
		if w.Code != status || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("status %d body %s", w.Code, w.Body.String())
		}
	}
	run(event, `{"confirm":true}`, false, 401, "Authentication")
	run(event, `{"confirm":false}`, true, 400, "confirmation")
	run("salary:invalid", `{"confirm":true}`, true, 404, "not found")
	run("salary:33333333-3333-3333-3333-333333333333", `{"confirm":true}`, true, 200, `"claimed":false`)
	run(event, `{"confirm":true}`, true, 200, `"claimed":true`)
	run(event, `{"confirm":true}`, true, 200, `"claimed":false`)
}
func TestNotificationFilters(t *testing.T) {
	for _, s := range []string{"limit=0", "limit=101", "offset=-1", "offset=100001", "limit=1&limit=2", "unreadOnly=1", "userId=bad", "%xx"} {
		if _, e := parseFilter(s); e == nil {
			t.Fatal("accepted", s)
		}
	}
	f, e := parseFilter("limit=5&offset=2&unreadOnly=true")
	if e != nil || f != (Filter{5, 2, true}) {
		t.Fatal(f, e)
	}
}
func TestNotificationHandlers(t *testing.T) {
	m := &mock{p: Preferences{true, true, true}}
	h := NewHandler(m, func(r *http.Request) (string, bool) { return user, r.Header.Get("X-Test-Auth") == "yes" })
	call := func(fn http.HandlerFunc, path, body string, auth bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if auth {
			r.Header.Set("X-Test-Auth", "yes")
		}
		w := httptest.NewRecorder()
		fn(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
		return w
	}
	call(h.List, "/", "", false, 401)
	if m.calls != 0 {
		t.Fatal("unauthorized store call")
	}
	w := call(h.List, "/?limit=5&unreadOnly=true", "", true, 200)
	if !strings.Contains(w.Body.String(), `"notifications":[]`) || m.filter.Limit != 5 || !m.filter.UnreadOnly {
		t.Fatal(w.Body.String())
	}
	call(h.GetPreferences, "/", "", true, 200)
	call(h.PutPreferences, "/", `{"salaryReceived":true,"splitCompleted":false,"allocationAlerts":true}`, true, 200)
	if m.p.SplitCompleted {
		t.Fatal("preferences unchanged")
	}
	for _, body := range []string{`{"salaryReceived":true}`, `{"salaryReceived":true,"splitCompleted":null,"allocationAlerts":true}`, `{"salaryReceived":true,"salaryReceived":false,"splitCompleted":false,"allocationAlerts":true}`, `{"salaryReceived":true,"splitCompleted":false,"allocationAlerts":true,"userId":"bad"}`, `{"salaryReceived":true,"splitCompleted":false,"allocationAlerts":true} {}`} {
		call(h.PutPreferences, "/", body, true, 400)
	}
	read := func(w http.ResponseWriter, r *http.Request) { h.Read(w, r, event) }
	call(read, "/", `{"confirm":false}`, true, 400)
	call(read, "/", `{"confirm":true}`, true, 200)
	call(func(w http.ResponseWriter, r *http.Request) {
		h.Read(w, r, "salary:33333333-3333-3333-3333-333333333333")
	}, "/", `{"confirm":true}`, true, 404)
	call(h.ReadAll, "/", `{"confirm":true}`, true, 200)
	call(h.ReadAll, "/", `{"confirm":false}`, true, 400)
}
