package wallets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const userA = "11111111-1111-4111-8111-111111111111"
const userB = "22222222-2222-4222-8222-222222222222"
const walletID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

type memoryStore struct {
	owner  string
	wallet Wallet
	err    error
}

func (s *memoryStore) Create(_ context.Context, u string, in Input) (Wallet, error) {
	if s.err != nil {
		return Wallet{}, s.err
	}
	s.owner = u
	s.wallet = Wallet{ID: walletID, Name: in.Name, Category: in.Category, TargetAmountKobo: in.TargetAmountKobo, Description: in.Description, Status: "active"}
	return s.wallet, nil
}
func (s *memoryStore) Get(_ context.Context, u, id string) (Wallet, error) {
	if s.err != nil {
		return Wallet{}, s.err
	}
	if s.owner != u || s.wallet.ID != id {
		return Wallet{}, ErrNotFound
	}
	return s.wallet, nil
}
func (s *memoryStore) List(_ context.Context, u string, limit, offset int) ([]Wallet, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.owner != u || offset > 0 {
		return nil, nil
	}
	return []Wallet{s.wallet}, nil
}
func (s *memoryStore) Update(ctx context.Context, u, id string, in Input) (Wallet, error) {
	if _, err := s.Get(ctx, u, id); err != nil {
		return Wallet{}, err
	}
	if s.wallet.Status != "active" {
		return Wallet{}, ErrNotFound
	}
	return s.Create(ctx, u, in)
}
func newTestHandler(t *testing.T, s Store) *Handler {
	t.Helper()
	h, err := NewHandler(s, func(r *http.Request) (string, bool) { v := r.Header.Get("X-Test-User"); return v, v != "" })
	if err != nil {
		t.Fatal(err)
	}
	return h
}
func request(t *testing.T, h func(http.ResponseWriter, *http.Request), method, url, user, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r.Header.Set("X-Test-User", user)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h(w, r)
	if w.Code != status {
		t.Fatalf("got %d want %d: %s", w.Code, status, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing cache control")
	}
	return w
}
func TestWalletLifecycle(t *testing.T) {
	s := &memoryStore{}
	h := newTestHandler(t, s)
	w := request(t, h.Create, "POST", "/api/wallets", userA, `{"name":" Emergency Fund ","category":"Emergency","targetAmountKobo":50000000,"description":"Rainy day"}`, 201)
	var got Wallet
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "Emergency Fund" || got.Category != "emergency" || got.TargetAmountKobo == nil || *got.TargetAmountKobo != 50000000 || got.Description != "Rainy day" || got.AvailableBalanceKobo != nil || got.BalanceStatus != "not_integrated" || got.Currency != "NGN" {
		t.Fatalf("unexpected wallet: %+v", got)
	}
	get := func(w http.ResponseWriter, r *http.Request) { h.Get(w, r, walletID) }
	put := func(w http.ResponseWriter, r *http.Request) { h.Update(w, r, walletID) }
	request(t, get, "GET", "/api/wallets/x", userA, "", 200)
	request(t, get, "GET", "/api/wallets/x", userB, "", 404)
	request(t, put, "PUT", "/api/wallets/x", userB, `{"name":"stolen","category":"rent"}`, 404)
	request(t, put, "PUT", "/api/wallets/x", userA, `{"name":"Emergency 2","category":"savings","targetAmountKobo":null}`, 200)
	if s.wallet.Name != "Emergency 2" || s.wallet.TargetAmountKobo != nil || s.wallet.Description != "" {
		t.Fatal("update not applied")
	}
	request(t, h.List, "GET", "/api/wallets?limit=1&offset=0", userA, "", 200)
	w = request(t, h.List, "GET", "/api/wallets", userB, "", 200)
	if !strings.Contains(w.Body.String(), `"wallets":[]`) {
		t.Fatal("cross-user wallet exposure")
	}
	s.wallet.Status = "archived"
	request(t, put, "PUT", "/api/wallets/x", userA, `{"name":"changed","category":"rent"}`, 404)
}
func TestInvalidWalletInput(t *testing.T) {
	invalid := []string{`{}`, `{"name":"","category":"rent"}`, `{"name":"x","category":"unsupported"}`, `{"name":"x","category":"rent","targetAmountKobo":0}`, `{"name":"x","category":"rent","targetAmountKobo":-1}`, `{"name":"x","category":"rent","targetAmountKobo":1.5}`, `{"name":"x","category":"rent","targetAmountKobo":"100"}`, `{"name":"x","category":"rent","targetAmountKobo":9007199254740992}`, `{"name":"x","name":"y","category":"rent"}`, `{"name":"x","category":"rent","userId":"other"}`, `{"name":"x","category":"rent","balanceKobo":500}`, `{"name":"x","category":"rent","status":"archived"}`, `{"name":"x","category":"rent"} {}`, `{"name":null,"category":"rent"}`, `{"name":"x","category":"rent","description":null}`, `{"name":"a\u0000b","category":"rent"}`, `{"name":"` + strings.Repeat("x", 101) + `","category":"rent"}`, `{"name":"x","category":"rent","description":"` + strings.Repeat("x", 501) + `"}`}
	for _, body := range invalid {
		if _, err := decodeInput(strings.NewReader(body)); err == nil {
			t.Errorf("accepted invalid body: %.100s", body)
		}
	}
	for _, cat := range []string{"Savings", "Emergency", "Rent", "Bills", "Education", "Travel", "Investment", "Other"} {
		if _, err := decodeInput(strings.NewReader(`{"name":"Wallet","category":"` + cat + `"}`)); err != nil {
			t.Fatal(err)
		}
	}
}
func TestAuthenticationAndPagination(t *testing.T) {
	s := &memoryStore{}
	h := newTestHandler(t, s)
	request(t, h.Create, "POST", "/api/wallets", "", `{"name":"x","category":"rent"}`, 401)
	request(t, h.List, "GET", "/api/wallets", "", "", 401)
	for _, q := range []string{"limit=0", "limit=101", "offset=-1", "limit=1&limit=2", "userId=x"} {
		request(t, h.List, "GET", "/api/wallets?"+q, userA, "", 400)
	}
	if s.owner != "" {
		t.Fatal("unauthorized mutation")
	}
}
func TestErrorRedaction(t *testing.T) {
	s := &memoryStore{err: errors.New("private database detail")}
	h := newTestHandler(t, s)
	w := request(t, h.List, "GET", "/api/wallets", userA, "", 500)
	if strings.Contains(w.Body.String(), "private database detail") {
		t.Fatal("error leaked")
	}
}
