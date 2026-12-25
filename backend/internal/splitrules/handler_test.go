package splitrules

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

const owner = "11111111-1111-4111-8111-111111111111"
const other = "22222222-2222-4222-8222-222222222222"
const dest = "33333333-3333-4333-8333-333333333333"
const ruleID = "44444444-4444-4444-8444-444444444444"
const payload = `{"name":"Emergency","destinationType":"wallet","destinationId":"` + dest + `","allocationType":"percentage","percentageBasisPoints":1000,"priority":1}`

type fake struct {
	v     Rule
	calls int
	err   error
}

func (f *fake) Create(_ context.Context, u string, in Input) (Rule, error) {
	f.calls++
	if f.err != nil {
		return Rule{}, f.err
	}
	if u != owner {
		return Rule{}, ErrNotFound
	}
	f.v = Rule{ID: ruleID, Input: in, Status: "draft", UpdatedAt: time.Unix(10, 0).UTC()}
	return f.v, nil
}
func (f *fake) Get(_ context.Context, u, id string) (Rule, error) {
	f.calls++
	if u != owner || id != f.v.ID {
		return Rule{}, ErrNotFound
	}
	return f.v, f.err
}
func (f *fake) List(_ context.Context, u, status string, l, o int) ([]Rule, error) {
	f.calls++
	if u != owner {
		return nil, nil
	}
	return []Rule{f.v}, f.err
}
func (f *fake) Change(_ context.Context, u, id string, c Change) (Rule, error) {
	f.calls++
	if u != owner || id != f.v.ID {
		return Rule{}, ErrNotFound
	}
	if f.err != nil {
		return Rule{}, f.err
	}
	if !f.v.UpdatedAt.Equal(c.ExpectedUpdatedAt) {
		return Rule{}, ErrConflict
	}
	s, e := nextStatus(f.v.Status, c.Action)
	if e != nil {
		return Rule{}, e
	}
	if c.Action == "edit" {
		f.v.Input = c.Input
	}
	f.v.Status = s
	f.v.UpdatedAt = f.v.UpdatedAt.Add(time.Second)
	return f.v, nil
}
func (f *fake) History(_ context.Context, u, id string, l, o int) ([]Allocation, error) {
	if u != owner || id != f.v.ID {
		return nil, ErrNotFound
	}
	return nil, f.err
}
func invoke(t *testing.T, f *fake, u, action, body string, want int) *httptest.ResponseRecorder {
	t.Helper()
	h, e := NewHandler(f, func(*http.Request) (string, bool) { return u, u != "" })
	if e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	switch action {
	case "create":
		h.Create(w, r)
	case "get":
		h.Get(w, r, ruleID)
	case "history":
		h.History(w, r, ruleID)
	default:
		h.Modify(w, r, ruleID, action)
	}
	if w.Code != want {
		t.Fatalf("%s status=%d want=%d body=%s", action, w.Code, want, w.Body.String())
	}
	return w
}
func TestRuleInput(t *testing.T) {
	for _, tc := range []struct {
		label, body string
		status      int
	}{
		{"percentage", payload, 201},
		{"fixed", `{"name":"Rent","destinationType":"wallet","destinationId":"` + dest + `","allocationType":"fixed","fixedAmountKobo":2500000,"priority":3}`, 201},
		{"zero percentage", strings.Replace(payload, "1000", "0", 1), 400},
		{"over 100 percent", strings.Replace(payload, "1000", "10001", 1), 400},
		{"fraction", strings.Replace(payload, "1000", "1.2", 1), 400},
		{"bad priority", strings.Replace(payload, `"priority":1`, `"priority":11`, 1), 400},
		{"both amounts", strings.Replace(payload, `"priority":1`, `"fixedAmountKobo":1,"priority":1`, 1), 400},
		{"missing amount", strings.Replace(payload, `"percentageBasisPoints":1000,`, "", 1), 400},
		{"status injection", strings.TrimSuffix(payload, "}") + `,"status":"active"}`, 400},
		{"owner injection", strings.TrimSuffix(payload, "}") + `,"userId":"` + owner + `"}`, 400},
		{"duplicate", strings.TrimSuffix(payload, "}") + `,"priority":2}`, 400},
		{"extra JSON", payload + `{}`, 400},
	} {
		t.Run(tc.label, func(t *testing.T) {
			f := &fake{}
			w := invoke(t, f, owner, "create", tc.body, tc.status)
			if tc.status == 400 && f.calls != 0 {
				t.Fatal("bad input reached storage")
			}
			if tc.status == 201 {
				var v Rule
				if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Status != "draft" || v.ExecutionEnabled {
					t.Fatal("wrong rule state")
				}
			}
		})
	}
}
func TestRuleLifecycle(t *testing.T) {
	f := &fake{}
	invoke(t, f, owner, "create", payload, 201)
	at := f.v.UpdatedAt.Format(time.RFC3339Nano)
	body := `{"confirm":true,"expectedUpdatedAt":"` + at + `"}`
	invoke(t, f, owner, "activate", `{"confirm":false,"expectedUpdatedAt":"`+at+`"}`, 400)
	f.err = ErrEligibility
	invoke(t, f, owner, "activate", body, 403)
	f.err = nil
	invoke(t, f, owner, "activate", body, 200)
	if f.v.Status != "active" || f.v.ExecutionEnabled {
		t.Fatal("invalid activation")
	}
	invoke(t, f, owner, "pause", body, 409)
	fresh := func() string {
		return `{"confirm":true,"expectedUpdatedAt":"` + f.v.UpdatedAt.Format(time.RFC3339Nano) + `"}`
	}
	invoke(t, f, owner, "delete", fresh(), 409)
	invoke(t, f, owner, "pause", fresh(), 200)
	invoke(t, f, owner, "delete", fresh(), 200)
	invoke(t, f, owner, "activate", fresh(), 409)
	invoke(t, f, other, "get", "", 404)
	invoke(t, f, other, "history", "", 404)
	invoke(t, f, "", "create", payload, 401)
	w := invoke(t, f, owner, "history", "", 200)
	if !strings.Contains(w.Body.String(), `"entries":[]`) {
		t.Fatal("missing empty history")
	}
}
func TestRuleErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
	}{{ErrConflict, 409}, {ErrPending, 409}, {ErrSetup, 409}, {errors.New("private database error"), 500}} {
		f := &fake{err: tc.err}
		w := invoke(t, f, owner, "create", payload, tc.code)
		if strings.Contains(w.Body.String(), "private database error") {
			t.Fatal("internal detail leaked")
		}
	}
}
func TestListFilters(t *testing.T) {
	f := &fake{v: Rule{ID: ruleID}}
	h, _ := NewHandler(f, func(*http.Request) (string, bool) { return owner, true })
	for _, tc := range []struct {
		q    string
		code int
	}{{"?status=draft&limit=1&offset=0", 200}, {"?status=unknown", 400}, {"?limit=0", 400}, {"?offset=-1", 400}, {"?limit=1&limit=2", 400}} {
		w := httptest.NewRecorder()
		h.List(w, httptest.NewRequest("GET", "/"+tc.q, nil))
		if w.Code != tc.code {
			t.Fatalf("%s: %d", tc.q, w.Code)
		}
	}
}

func TestEditReviewAndConfirmation(t *testing.T) {
	f := &fake{}
	invoke(t, f, owner, "create", payload, 201)
	old := f.v.UpdatedAt.Format(time.RFC3339Nano)
	edit := strings.TrimSuffix(strings.Replace(payload, `"priority":1`, `"priority":4`, 1), "}") + `,"expectedUpdatedAt":"` + old + `"}`
	invoke(t, f, owner, "edit", edit, 200)
	if f.v.Priority != 4 || f.v.Status != "draft" {
		t.Fatal("edit did not update draft")
	}
	invoke(t, f, owner, "edit", edit, 409)
	invoke(t, f, owner, "activate", `{"confirm":true}`, 400)
	invoke(t, f, owner, "activate", `{"confirm":true,"confirm":false,"expectedUpdatedAt":"`+old+`"}`, 400)
	invoke(t, f, owner, "activate", `{"confirm":true,"expectedUpdatedAt":"`+old+`"}`, 409)
}
