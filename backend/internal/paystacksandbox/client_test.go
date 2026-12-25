package paystacksandbox

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const acct = `{"status":true,"data":{"id":22,"account_name":"TEST ONLY","account_number":"1234567890","currency":"NGN","active":true,"assigned":true,"bank":{"slug":"test-bank","name":"Test Bank"},"customer":{"customer_code":"CUS_abc123"}}}`

func mock(t *testing.T, body string) *Client {
	t.Helper()
	c, e := New("sk_test_fixture_not_real")
	if e != nil {
		t.Fatal(e)
	}
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.paystack.co" || r.Header.Get("Authorization") != "Bearer sk_test_fixture_not_real" {
			t.Fatal("wrong destination or auth")
		}
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"preferred_bank":"test-bank"`) {
				t.Fatal("not test bank")
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	return c
}
func TestAccount(t *testing.T) {
	ctx := context.Background()
	c := mock(t, acct)
	if _, e := c.CreateAccount(ctx, "CUS_abc123", false); e == nil {
		t.Fatal("missing confirmation")
	}
	if _, e := c.CreateAccount(ctx, "CUS_abc123", true); e != nil {
		t.Fatal(e)
	}
	if _, e := c.FetchAccount(ctx, 22, "CUS_other"); e == nil {
		t.Fatal("wrong customer")
	}
	if _, e := mock(t, strings.ReplaceAll(acct, "test-bank", "live-bank")).FetchAccount(ctx, 22, "CUS_abc123"); e == nil {
		t.Fatal("live bank accepted")
	}
	if _, e := New("sk_live_fixture_not_real"); e == nil {
		t.Fatal("live key accepted")
	}
}
func TestReceiptMatch(t *testing.T) {
	a, e := mock(t, acct).FetchAccount(context.Background(), 22, "CUS_abc123")
	if e != nil {
		t.Fatal(e)
	}
	v := transaction{ID: 9, Domain: "test", Status: "success", Reference: "test-ref", Amount: 500000, Currency: "NGN", Channel: "dedicated_nuban", PaidAt: time.Now().UTC().Format(time.RFC3339)}
	v.Customer.Code = a.Customer.Code
	v.Authorization.Receiver = a.AccountNumber
	v.Authorization.Channel = "dedicated_nuban"
	out, e := match(v, a, "test-ref", 500000)
	if e != nil || !out.ProviderVerified || out.LedgerPosted || out.SplitExecuted {
		t.Fatal(out, e)
	}
	for _, mut := range []func(*transaction){func(v *transaction) { v.Domain = "live" }, func(v *transaction) { v.Status = "pending" }, func(v *transaction) { v.Amount++ }, func(v *transaction) { v.Reference = "wrong" }, func(v *transaction) { v.Currency = "USD" }, func(v *transaction) { v.Channel = "card" }, func(v *transaction) { v.Customer.Code = "CUS_wrong" }, func(v *transaction) { v.Authorization.Receiver = "0000000000" }, func(v *transaction) { v.PaidAt = "" }} {
		x := v
		mut(&x)
		if _, e := match(x, a, "test-ref", 500000); e == nil {
			t.Fatal("mismatch accepted", x)
		}
	}
}
func TestVerifyHTTP(t *testing.T) {
	c, _ := New("sk_test_fixture_not_real")
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		b := acct
		if strings.HasPrefix(r.URL.Path, "/transaction/verify/") {
			b = `{"status":true,"data":{"id":9,"domain":"test","status":"success","reference":"test-ref","amount":500000,"currency":"NGN","channel":"dedicated_nuban","paid_at":"2020-01-01T00:00:00Z","customer":{"customer_code":"CUS_abc123"},"authorization":{"channel":"dedicated_nuban","receiver_bank_account_number":"1234567890"}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(b)), Header: make(http.Header)}, nil
	})
	if _, e := c.Verify(context.Background(), 22, "CUS_abc123", "test-ref", 500000); e != nil {
		t.Fatal(e)
	}
}
