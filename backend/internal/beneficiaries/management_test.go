package beneficiaries

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeManagementStore struct {
	fakeStore
	blocked   bool
	linked    *LinkedRule
	mutations int
}

func (s *fakeManagementStore) UpdateMetadata(ctx context.Context, owner, id string, in MetadataInput) (Beneficiary, error) {
	b, e := s.Get(ctx, owner, id)
	if e != nil || b.Status != "active" {
		return Beneficiary{}, ErrNotFound
	}
	b.Name = in.Name
	b.Category = in.Category
	b.Narration = in.Narration
	s.record = b
	s.mutations++
	return b, nil
}
func (s *fakeManagementStore) ArchiveBeneficiary(ctx context.Context, owner, id string) (Beneficiary, error) {
	b, e := s.Get(ctx, owner, id)
	if e != nil {
		return b, e
	}
	if b.Status == "archived" {
		return b, nil
	}
	if s.blocked {
		return Beneficiary{}, ErrArchiveBlocked
	}
	b.Status = "archived"
	s.record = b
	s.mutations++
	return b, nil
}
func (s *fakeManagementStore) BeneficiaryActivity(ctx context.Context, owner, id string, limit, offset int) (ActivityPage, error) {
	_, e := s.Get(ctx, owner, id)
	if e != nil {
		return ActivityPage{}, e
	}
	return ActivityPage{BeneficiaryID: id, Limit: limit, Offset: offset, LinkedSplitRule: s.linked, Scope: "split_allocations_only"}, nil
}
func managementFixture(t *testing.T) (*Handler, *fakeManagementStore, *fakeProvider) {
	t.Helper()
	s := &fakeManagementStore{fakeStore: fakeStore{owner: ownerID, record: Beneficiary{ID: beneficiaryID, Name: "Mum", Category: "family", Status: "active", BankCode: "057", Last4: "0001", Masked: "******0001", AccountName: "QA TEST"}}}
	p := &fakeProvider{}
	h, e := NewHandler(s, p, func(*http.Request) (string, bool) { return ownerID, true })
	if e != nil {
		t.Fatal(e)
	}
	return h, s, p
}
func TestBeneficiaryMetadataEdit(t *testing.T) {
	h, s, p := managementFixture(t)
	for _, tc := range []struct {
		body string
		code int
	}{{`{"name":"Family Support","category":"Family","paymentNarration":"Monthly support"}`, 200}, {`{"name":"","category":"family"}`, 400}, {`{"name":"Mum","category":"bad"}`, 400}, {`{"name":"Mum","category":"family","accountNumber":"1000000001"}`, 400}, {`{"name":"Mum","category":"family","bankCode":"057"}`, 400}, {`{"name":"Mum","name":"Other","category":"family"}`, 400}, {`{"name":"Mum","category":"family","userId":"other"}`, 400}} {
		w := httptest.NewRecorder()
		h.Update(w, request(tc.body), beneficiaryID)
		if w.Code != tc.code {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
	}
	if s.mutations != 1 || s.record.Name != "Family Support" || s.record.BankCode != "057" || s.record.AccountName != "QA TEST" || p.calls != 0 {
		t.Fatal("unexpected metadata edit")
	}
}
func TestBeneficiaryArchive(t *testing.T) {
	h, s, _ := managementFixture(t)
	for _, body := range []string{`{"confirm":false}`, `{"confirm":null}`, `{"confirm":"true"}`, `{"confirm":true,"confirm":true}`, `{"confirm":true} {}`, `{}`} {
		w := httptest.NewRecorder()
		h.Archive(w, request(body), beneficiaryID)
		if w.Code != 400 {
			t.Fatalf("confirmation accepted: %s", body)
		}
	}
	s.blocked = true
	w := httptest.NewRecorder()
	h.Archive(w, request(`{"confirm":true}`), beneficiaryID)
	if w.Code != 409 || s.mutations != 0 {
		t.Fatal("blocked archive")
	}
	s.blocked = false
	for i := 0; i < 2; i++ {
		w = httptest.NewRecorder()
		h.Archive(w, request(`{"confirm":true}`), beneficiaryID)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	if s.record.Status != "archived" || s.mutations != 1 {
		t.Fatal("repeat archive changed record")
	}
	w = httptest.NewRecorder()
	h.Update(w, request(`{"name":"Other","category":"family"}`), beneficiaryID)
	if w.Code != 404 {
		t.Fatal("archived edit accepted")
	}
}
func TestBeneficiaryActivityAndOwnership(t *testing.T) {
	h, s, _ := managementFixture(t)
	s.linked = &LinkedRule{ID: "rule", Status: "draft"}
	w := httptest.NewRecorder()
	h.Activity(w, httptest.NewRequest("GET", "/?limit=5&offset=2", nil), beneficiaryID)
	var page ActivityPage
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Limit != 5 || page.Offset != 2 || page.Entries == nil || page.LinkedSplitRule == nil {
		t.Fatal(w.Body.String())
	}
	for _, q := range []string{"?limit=0", "?offset=-1", "?limit=1&limit=2", "?unexpected=2", "?limit=%zz"} {
		w = httptest.NewRecorder()
		h.Activity(w, httptest.NewRequest("GET", "/"+q, nil), beneficiaryID)
		if w.Code != 400 {
			t.Fatal(q)
		}
	}
	s.owner = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	w = httptest.NewRecorder()
	h.Activity(w, httptest.NewRequest("GET", "/", nil), beneficiaryID)
	if w.Code != 404 {
		t.Fatal("cross-user read")
	}
	w = httptest.NewRecorder()
	h.Archive(w, request(`{"confirm":true}`), beneficiaryID)
	if w.Code != 404 {
		t.Fatal("cross-user archive")
	}
	w = httptest.NewRecorder()
	h.Update(w, request(`{"name":"Other","category":"family"}`), beneficiaryID)
	if w.Code != 404 {
		t.Fatal("cross-user edit")
	}
	h.owner = func(*http.Request) (string, bool) { return "", false }
	w = httptest.NewRecorder()
	h.Activity(w, httptest.NewRequest("GET", "/", nil), beneficiaryID)
	if w.Code != 401 {
		t.Fatal("unauthenticated read")
	}
}
