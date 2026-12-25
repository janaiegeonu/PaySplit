package wallets

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type activityMock struct {
	memoryStore
	blocked bool
}

func (s *activityMock) WalletActivity(ctx context.Context, u, id string, limit, offset int) (ActivityPage, error) {
	if _, err := s.Get(ctx, u, id); err != nil {
		return ActivityPage{}, err
	}
	return ActivityPage{WalletID: id, Entries: []ActivityEntry{}, Limit: limit, Offset: offset, Scope: "ledger_journals_only"}, nil
}
func (s *activityMock) ArchiveWallet(ctx context.Context, u, id string) (Wallet, error) {
	w, err := s.Get(ctx, u, id)
	if err != nil {
		return Wallet{}, err
	}
	if s.blocked {
		return Wallet{}, ErrArchiveBlocked
	}
	w.Status = "archived"
	s.wallet = w
	return w, nil
}
func TestActivityAndArchiveHTTP(t *testing.T) {
	s := &activityMock{memoryStore: memoryStore{owner: userA, wallet: Wallet{ID: walletID, Status: "active"}}}
	h := newTestHandler(t, s)
	a := func(w http.ResponseWriter, r *http.Request) { h.Activity(w, r, walletID) }
	z := func(w http.ResponseWriter, r *http.Request) { h.Archive(w, r, walletID) }
	w := request(t, a, "GET", "/activity?limit=3&offset=1", userA, "", 200)
	var page ActivityPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || page.Entries == nil || page.Limit != 3 || page.Offset != 1 || page.LinkedSplitRule != nil {
		t.Fatal("unexpected page", err)
	}
	request(t, a, "GET", "/activity?limit=0", userA, "", 400)
	request(t, a, "GET", "/activity?limit=2&limit=3", userA, "", 400)
	request(t, a, "GET", "/activity", userB, "", 404)
	request(t, a, "GET", "/activity", "", "", 401)
	request(t, z, "POST", "/archive", userB, `{"confirm":true}`, 404)
	request(t, z, "POST", "/archive", "", `{"confirm":true}`, 401)
	for _, body := range []string{`{}`, `{"confirm":false}`, `{"confirm":true,"confirm":true}`, `{"confirm":true,"userId":"x"}`, `{"confirm":true} {}`, `{"Confirm":true}`, `{"confirm":1}`} {
		request(t, z, "POST", "/archive", userA, body, 400)
	}
	s.blocked = true
	request(t, z, "POST", "/archive", userA, `{"confirm":true}`, 409)
	s.blocked = false
	w = request(t, z, "POST", "/archive", userA, `{"confirm":true}`, 200)
	if !strings.Contains(w.Body.String(), `"status":"archived"`) {
		t.Fatal("archive not reflected")
	}
	request(t, z, "POST", "/archive", userA, `{"confirm":true}`, 200)
}
