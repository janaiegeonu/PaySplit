package beneficiaries

import (
	"context"
	"github.com/janaiegeonu/PaySplit/backend/integrations/paystack"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const ownerID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
const beneficiaryID = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"

type fakeProvider struct{ calls int }

func (p *fakeProvider) ListBanks(context.Context) ([]paystack.Bank, error) {
	return []paystack.Bank{{ID: 21, Code: "057", Name: "Zenith Bank"}}, nil
}
func (p *fakeProvider) ResolveBankAccount(_ context.Context, code, num string) (paystack.BankResolution, error) {
	p.calls++
	return paystack.BankResolution{Bank: paystack.Bank{ID: 21, Code: code, Name: "Zenith Bank"}, AccountNumber: num, AccountName: "QA TEST"}, nil
}

type fakeStore struct {
	calls  int
	owner  string
	record Beneficiary
}

func (s *fakeStore) Create(_ context.Context, owner string, in Input, v paystack.BankResolution) (Beneficiary, error) {
	s.calls++
	s.owner = owner
	s.record = Beneficiary{ID: beneficiaryID, Name: in.Name, Category: in.Category, AccountName: v.AccountName, Last4: v.AccountNumber[6:], Masked: "******" + v.AccountNumber[6:], LookupEnvironment: "test"}
	return s.record, nil
}
func (s *fakeStore) Get(_ context.Context, owner, id string) (Beneficiary, error) {
	if s.owner != owner || s.record.ID != id {
		return Beneficiary{}, ErrNotFound
	}
	return s.record, nil
}
func (s *fakeStore) List(_ context.Context, owner string, _, _ int) ([]Beneficiary, error) {
	if owner != s.owner {
		return nil, nil
	}
	return []Beneficiary{s.record}, nil
}
func request(body string) *http.Request {
	r := httptest.NewRequest("POST", "/api/beneficiaries", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

const valid = `{"name":"Mum test","category":"Family","bankCode":"057","accountNumber":"1000000001","confirmedAccountName":"QA TEST"}`

func TestCreateBeneficiary(t *testing.T) {
	for _, tc := range []struct {
		body          string
		status, calls int
	}{{valid, 201, 1}, {strings.Replace(valid, "QA TEST", "OTHER", 1), 409, 0}, {strings.Replace(valid, "1000000001", "1234567890", 1), 400, 0}, {strings.Replace(valid, "Family", "invalid", 1), 400, 0}, {strings.Replace(valid, `"name":`, `"userId":"other","name":`, 1), 400, 0}, {strings.Replace(valid, `"name":`, `"name":"extra","name":`, 1), 400, 0}, {valid + `{}`, 400, 0}} {
		s := &fakeStore{}
		p := &fakeProvider{}
		h, _ := NewHandler(s, p, func(*http.Request) (string, bool) { return ownerID, true })
		w := httptest.NewRecorder()
		h.Create(w, request(tc.body))
		if w.Code != tc.status || s.calls != tc.calls {
			t.Fatalf("unexpected response %d %s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "1000000001") {
			t.Fatal("account number exposed")
		}
		if w.Code == 201 && s.owner != ownerID {
			t.Fatal("wrong owner")
		}
	}
}
func TestBeneficiaryOwnership(t *testing.T) {
	s := &fakeStore{owner: "cccccccc-cccc-cccc-cccc-cccccccccccc", record: Beneficiary{ID: beneficiaryID}}
	h, _ := NewHandler(s, &fakeProvider{}, func(*http.Request) (string, bool) { return ownerID, true })
	w := httptest.NewRecorder()
	h.Get(w, httptest.NewRequest("GET", "/", nil), beneficiaryID)
	if w.Code != 404 {
		t.Fatal("cross-user access")
	}
	h.owner = func(*http.Request) (string, bool) { return "", false }
	w = httptest.NewRecorder()
	h.Create(w, request(valid))
	if w.Code != 401 || s.calls != 0 {
		t.Fatal("unauthenticated creation")
	}
}
func TestLookupRateLimit(t *testing.T) {
	p := &fakeProvider{}
	h, _ := NewHandler(&fakeStore{}, p, func(*http.Request) (string, bool) { return ownerID, true })
	for i := 0; i < 11; i++ {
		w := httptest.NewRecorder()
		h.Resolve(w, request(`{"bankCode":"057","accountNumber":"1000000001"}`))
		want := 200
		if i == 10 {
			want = 429
		}
		if w.Code != want {
			t.Fatal(w.Code)
		}
	}
	if p.calls != 10 {
		t.Fatal("limit did not stop lookup")
	}
}
