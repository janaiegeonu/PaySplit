package paystack

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBeneficiaryBankResolution(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"actual sandbox shape", `{"status":true,"data":{"account_number":"1000000001","account_name":"QA TEST","bank_id":21}}`, true},
		{"wrong bank", `{"status":true,"data":{"account_number":"1000000001","account_name":"QA TEST","bank_id":9}}`, false},
		{"wrong number", `{"status":true,"data":{"account_number":"1000000002","account_name":"QA TEST","bank_id":21}}`, false},
		{"missing bank ID", `{"status":true,"data":{"account_number":"1000000001","account_name":"QA TEST"}}`, false},
		{"empty account name", `{"status":true,"data":{"account_number":"1000000001","account_name":" ","bank_id":21}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := NewClient(Config{SecretKey: "sk_test_mock"})
			calls := 0
			c.httpClient.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Authorization") != "Bearer sk_test_mock" || r.Method != "GET" {
					t.Fatal("unexpected auth/method")
				}
				body := tc.body
				switch r.URL.Path {
				case "/bank":
					if r.URL.Query().Get("country") != "nigeria" {
						t.Fatal("country filter missing")
					}
					body = `{"status":true,"data":[{"id":21,"code":"057","name":"Zenith Bank","active":true,"is_deleted":false,"currency":"NGN","country":"Nigeria","type":"nuban"}]}`
				case "/bank/resolve":
					if r.URL.Query().Get("bank_code") != "057" || r.URL.Query().Get("account_number") != "1000000001" {
						t.Fatal("wrong account query")
					}
				default:
					t.Fatal("unexpected path")
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			a, e := c.ResolveBankAccount(context.Background(), "057", "1000000001")
			if (e == nil) != tc.ok || calls != 2 {
				t.Fatalf("unexpected result: %v", e)
			}
			if tc.ok {
				raw, _ := json.Marshal(a)
				if a.Bank.ID != 21 || strings.Contains(string(raw), "1000000001") {
					t.Fatal("wrong bank or leaked account number")
				}
			}
		})
	}
}
func TestBeneficiaryDirectoryPagination(t *testing.T) {
	c, _ := NewClient(Config{SecretKey: "sk_test_mock"})
	calls := 0
	c.httpClient.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/bank" || r.URL.Query().Get("use_cursor") != "true" || (calls == 1 && r.URL.Query().Get("next") != "") || (calls == 2 && r.URL.Query().Get("next") != "page-two") {
			t.Fatal("wrong pagination")
		}
		n := 100
		if calls == 2 {
			n = 2
		}
		rows := []map[string]any{}
		for i := 0; i < n; i++ {
			id := (calls-1)*100 + i + 1
			rows = append(rows, map[string]any{"id": id, "code": fmt.Sprintf("%03d", id), "name": fmt.Sprintf("Bank %d", id), "active": true, "is_deleted": false, "country": "Nigeria", "currency": "NGN", "type": "nuban"})
		}
		var next any
		if calls == 1 {
			next = "page-two"
		}
		raw, _ := json.Marshal(map[string]any{"status": true, "data": rows, "meta": map[string]any{"next": next}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	})
	banks, e := c.ListBanks(context.Background())
	if e != nil || len(banks) != 102 || calls != 2 {
		t.Fatalf("pagination failed: %d %d %v", len(banks), calls, e)
	}
}

func TestSandboxFixtureLookup(t *testing.T) {
	c, _ := NewClient(Config{SecretKey: "sk_test_mock"})
	calls := 0
	c.httpClient.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/bank/resolve" || r.URL.Query().Get("bank_code") != "057" || r.URL.Query().Get("account_number") != "1000000001" {
			t.Fatal("unexpected fixture request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":true,"data":{"account_number":"1000000001","account_name":"QA TEST","bank_id":21}}`))}, nil
	})
	p := NewSandboxFixtureLookup(c)
	banks, e := p.ListBanks(context.Background())
	if e != nil || len(banks) != 1 || banks[0].ID != 21 || calls != 0 {
		t.Fatal("fixture directory failed")
	}
	if _, e = p.ResolveBankAccount(context.Background(), "057", "1000000002"); e == nil || calls != 0 {
		t.Fatal("arbitrary account accepted")
	}
	a, e := p.ResolveBankAccount(context.Background(), "057", "1000000001")
	if e != nil || a.AccountName != "QA TEST" || calls != 1 {
		t.Fatalf("fixture lookup failed: %v", e)
	}
}

func TestDirectoryShortPageWithCursor(t *testing.T) {
	c, _ := NewClient(Config{SecretKey: "sk_test_mock"})
	calls := 0
	c.httpClient.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body := `{"status":true,"data":[{"id":21,"code":"057","name":"Zenith Bank","active":true,"country":"Nigeria","currency":"NGN","type":"nuban"}],"meta":{"next":"more"}}`
		if calls == 2 {
			if r.URL.Query().Get("next") != "more" {
				t.Fatal("missing cursor")
			}
			body = `{"status":true,"data":[{"id":22,"code":"058","name":"GTBank","active":true,"country":"Nigeria","currency":"NGN","type":"nuban"}],"meta":{"next":null}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	b, e := c.ListBanks(context.Background())
	if e != nil || len(b) != 2 || calls != 2 {
		t.Fatalf("short page lost cursor: %v", e)
	}
}
