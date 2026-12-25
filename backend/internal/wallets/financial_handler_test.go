package wallets

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

type financialTestStore struct {
	memoryStore
	record FinancialRecord
}

func (s *financialTestStore) ReadWalletFinancials(_ context.Context, owner, id string) (FinancialRecord, error) {
	if owner != s.record.OwnerID || id != s.record.Wallet.ID {
		return FinancialRecord{}, ErrNotFound
	}
	return s.record, nil
}
func (s *financialTestStore) ListWalletFinancials(_ context.Context, owner string, limit, offset int) ([]FinancialRecord, error) {
	if owner != s.record.OwnerID || offset > 0 {
		return nil, nil
	}
	return []FinancialRecord{s.record}, nil
}
func TestFinancialRoutes(t *testing.T) {
	s := &financialTestStore{record: financialRecord()}
	h := newTestHandler(t, s)
	get := func(w http.ResponseWriter, r *http.Request) { h.Get(w, r, walletID) }
	w := request(t, get, "GET", "/api/wallets/"+walletID, userA, "", 200)
	var v FinancialView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.PostedBalanceKobo == nil || *v.PostedBalanceKobo != 12500000 {
		t.Fatalf("unexpected detail: %s", w.Body.String())
	}
	request(t, get, "GET", "/api/wallets/"+walletID, userB, "", 404)
	request(t, get, "GET", "/api/wallets/"+walletID, "", "", 401)
	w = request(t, h.List, "GET", "/api/wallets?limit=1", userA, "", 200)
	var list struct {
		Wallets []FinancialView `json:"wallets"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Wallets) != 1 || list.Wallets[0].PostedBalanceKobo == nil {
		t.Fatalf("unexpected list: %s", w.Body.String())
	}
	w = request(t, h.List, "GET", "/api/wallets", userB, "", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Wallets) != 0 {
		t.Fatal("foreign wallet exposed")
	}
	s.record.Ledger.Currency = "USD"
	request(t, get, "GET", "/api/wallets/"+walletID, userA, "", 500)
}
