package admin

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
	hash    string
	revoked bool
	query   Query
	calls   int
}

func (f *fakeStore) Login(_ context.Context, e, p, h string) (Identity, time.Time, error) {
	if e != "admin@example.invalid" || p != "test-password-123" {
		return Identity{}, time.Time{}, ErrUnauthorized
	}
	f.hash = h
	f.revoked = false
	return Identity{ID: "admin-test", Role: "observer"}, time.Now().Add(time.Hour), nil
}
func (f *fakeStore) Read(_ context.Context, h string, q Query) (any, error) {
	f.calls++
	if h != f.hash || f.revoked {
		return nil, ErrUnauthorized
	}
	f.query = q
	return map[string]any{"role": "observer"}, nil
}
func (f *fakeStore) Logout(_ context.Context, h string) error {
	if h != f.hash || f.revoked {
		return ErrUnauthorized
	}
	f.revoked = true
	return nil
}
func request(t *testing.T, fn http.HandlerFunc, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", token)
	}
	w := httptest.NewRecorder()
	fn(w, r)
	return w
}
func TestAdminSessionBoundary(t *testing.T) {
	f := &fakeStore{}
	h := NewHandler(f)
	read := func(w http.ResponseWriter, r *http.Request) { h.Read(w, r, "users", "") }
	for _, token := range []string{"", "Bearer customer-token", "Bearer invalid", "psadm_" + strings.Repeat("A", 43)} {
		w := request(t, read, "GET", "/api/admin/users", "", token)
		if w.Code != 401 || f.calls != 0 {
			t.Fatal("unauthenticated request accepted")
		}
	}
	w := request(t, h.Login, "POST", "/api/admin/login", `{"email":"admin@example.invalid","password":"test-password-123"}`, "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var a LoginResult
	if e := json.Unmarshal(w.Body.Bytes(), &a); e != nil {
		t.Fatal(e)
	}
	if f.hash == a.AccessToken || f.hash != hashToken(a.AccessToken) || len(f.hash) != 64 {
		t.Fatal("raw token stored")
	}
	auth := "Bearer " + a.AccessToken
	w = request(t, read, "GET", "/api/admin/users?q=Janai&limit=5&offset=2", "", auth)
	if w.Code != 200 || f.query.Search != "Janai" || f.query.Limit != 5 || f.query.Offset != 2 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("authorized query failed", w.Code)
	}
	for _, q := range []string{"?limit=0", "?limit=101", "?limit=1&limit=2", "?offset=-1", "?role=admin", "?q=%zz"} {
		w = request(t, read, "GET", "/api/admin/users"+q, "", auth)
		if w.Code != 400 {
			t.Fatal("invalid query accepted", q, w.Code)
		}
	}
	w = request(t, h.Logout, "POST", "/api/admin/logout", "", auth)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	w = request(t, read, "GET", "/api/admin/users", "", auth)
	if w.Code != 401 {
		t.Fatal("revoked token accepted")
	}
}
func TestAdminLoginValidation(t *testing.T) {
	h := NewHandler(&fakeStore{})
	for _, body := range []string{`{"email":"admin@example.invalid","password":"test-password-123","role":"superadmin"}`, `{"email":"admin@example.invalid","email":"other@example.invalid","password":"test-password-123"}`, `{"email":"admin@example.invalid","password":"short"}`, `{"email":"admin@example.invalid","password":"test-password-123"} {}`} {
		w := request(t, h.Login, "POST", "/api/admin/login", body, "")
		if w.Code != 400 {
			t.Fatal("invalid body accepted", w.Code)
		}
	}
	w := request(t, h.Login, "POST", "/api/admin/login", `{"email":"admin@example.invalid","password":"wrong-password-123"}`, "")
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	for i := 0; i < 5; i++ {
		request(t, h.Login, "POST", "/api/admin/login", `{}`, "")
	}
	w = request(t, h.Login, "POST", "/api/admin/login", `{}`, "")
	if w.Code != 429 {
		t.Fatal("rate limit missing", w.Code)
	}
}
func TestLocalAdminOnly(t *testing.T) {
	h := localOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, c := range []struct {
		addr   string
		status int
	}{{"127.0.0.1:123", 204}, {"[::1]:123", 204}, {"192.0.2.1:123", 403}, {"bad", 403}} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.status {
			t.Fatal(c, w.Code)
		}
	}
}
func TestAdminValidation(t *testing.T) {
	if ValidPassword(strings.Repeat("a", 73)) || ValidPassword("short") || !ValidPassword("test-password-123") || ValidEmail("Name <admin@example.invalid>") || !ValidEmail("admin@example.invalid") || ValidName(" ") {
		t.Fatal("invalid validation")
	}
	r := httptest.NewRequest("GET", "/", nil)
	if _, e := parseQuery(r, "user", "bad"); !errors.Is(e, ErrNotFound) {
		t.Fatal(e)
	}
}
