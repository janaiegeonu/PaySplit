package salaryschedule

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	days   map[string]*int
	err    error
	writes int
}

func (s *fakeStore) GetDay(_ context.Context, id string) (*int, bool, error) {
	day, ok := s.days[id]
	return day, ok, s.err
}
func (s *fakeStore) SetDay(_ context.Context, id string, day int) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	if _, ok := s.days[id]; !ok {
		return false, nil
	}
	s.days[id] = &day
	s.writes++
	return true, nil
}
func TestHandlers(t *testing.T) {
	original := 15
	store := &fakeStore{days: map[string]*int{"alice": nil, "bob": &original}}
	// A test-only identity source, not used by production registration.
	h, err := NewHandler(store, func(r *http.Request) (string, bool) { id := r.Header.Get("X-Test-User"); return id, id != "" })
	if err != nil {
		t.Fatal(err)
	}
	h.now = func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }
	call := func(method, user, body, contentType string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/salary-schedule", strings.NewReader(body))
		r.Header.Set("X-Test-User", user)
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		if method == "GET" {
			h.Get(w, r)
		} else {
			h.Put(w, r)
		}
		return w
	}
	check := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("want %d got %d: %s", want, w.Code, w.Body)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
	}
	check(call("GET", "", "", ""), 401)
	check(call("PUT", "", `{"expectedSalaryDay":25}`, "application/json"), 401)
	check(call("PUT", "alice", `{"expectedSalaryDay":25}`, "text/plain"), 415)
	check(call("PUT", "missing", `{"expectedSalaryDay":25}`, "application/json"), 409)
	w := call("GET", "missing", "", "")
	check(w, 200)
	if !strings.Contains(w.Body.String(), `"status":"profile_required"`) {
		t.Fatal(w.Body.String())
	}
	w = call("GET", "alice", "", "")
	check(w, 200)
	if !strings.Contains(w.Body.String(), `"status":"not_configured"`) {
		t.Fatal(w.Body.String())
	}
	for _, body := range []string{`{}`, `null`, `[]`, `{"expectedSalaryDay":null}`, `{"expectedSalaryDay":0}`, `{"expectedSalaryDay":32}`, `{"expectedSalaryDay":1.5}`, `{"expectedSalaryDay":"25"}`, `{"expectedSalaryDay":25,"userId":"bob"}`, `{"expectedSalaryDay":25,"expectedSalaryDay":26}`, `{"expectedSalaryDay":25} {}`, `{"expectedSalaryDay":25}` + strings.Repeat(" ", 1025)} {
		check(call("PUT", "alice", body, "application/json"), 400)
	}
	if store.writes != 0 {
		t.Fatal("invalid request modified storage")
	}
	w = call("PUT", "alice", `{"expectedSalaryDay":31}`, "application/json")
	check(w, 200)
	var result Schedule
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ExpectedSalaryDay == nil || *result.ExpectedSalaryDay != 31 || *result.NextExpectedSalaryDate != "2026-12-31" {
		t.Fatal(w.Body.String())
	}
	check(call("PUT", "alice", `{"expectedSalaryDay":25}`, "application/json"), 200)
	w = call("GET", "alice", "", "")
	check(w, 200)
	if !strings.Contains(w.Body.String(), `"expectedSalaryDay":25`) {
		t.Fatal(w.Body.String())
	}
	if *store.days["bob"] != 15 {
		t.Fatal("other user's schedule modified")
	}
	store.err = errors.New("sensitive database error")
	w = call("GET", "alice", "", "")
	check(w, 500)
	if strings.Contains(w.Body.String(), "sensitive") {
		t.Fatal("leaked database error")
	}
}
