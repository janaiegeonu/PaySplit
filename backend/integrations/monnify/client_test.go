package monnify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testRef = "paysplit-probe-fixture-123"

func testConfig() Config {
	return Config{Environment: "sandbox", BaseURL: sandboxBaseURL, APIKey: "MK_TEST_example", SecretKey: "SK_TEST_example", ContractCode: "1234567890"}
}
func mockClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	c, err := NewClient(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	c.baseURL = s.URL
	return c
}
func reply(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"requestSuccessful": true, "responseCode": "0", "responseBody": body})
}
func authReply(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	k, s, ok := r.BasicAuth()
	if !ok || k != "MK_TEST_example" || s != "SK_TEST_example" || r.Method != "POST" {
		t.Error("wrong auth request")
	}
	reply(w, map[string]any{"accessToken": "mock-token", "expiresIn": 3600})
}
func reservation(ref string, banks ...string) ReservedAccount {
	r := ReservedAccount{ContractCode: "1234567890", AccountReference: ref, ReservationReference: "mock-reservation", AccountName: "Pay", Currency: "NGN", Status: "ACTIVE"}
	for i, b := range banks {
		r.Accounts = append(r.Accounts, BankAccount{BankCode: b, BankName: "Test Bank", AccountNumber: fmt.Sprintf("%010d", i+1)})
	}
	return r
}
func TestConfig(t *testing.T) {
	for _, change := range []func(*Config){func(c *Config) { c.Environment = "live" }, func(c *Config) { c.BaseURL = "https://sandbox.monnify.com.evil.example" }, func(c *Config) { c.APIKey = "MK_PROD_abc" }, func(c *Config) { c.SecretKey = "SK_PROD_abc" }, func(c *Config) { c.ContractCode = "" }} {
		cfg := testConfig()
		change(&cfg)
		if _, err := NewClient(cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Fatal("unsafe config accepted")
		}
	}
	if _, err := NewClient(testConfig()); err != nil {
		t.Fatal(err)
	}
}
func TestGetAndTokenRenewal(t *testing.T) {
	var auths atomic.Int32
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			auths.Add(1)
			authReply(t, w, r)
			return
		}
		if r.Method != "GET" || r.URL.Path != reservedPath+"/"+testRef || r.Header.Get("Authorization") != "Bearer mock-token" {
			t.Error("wrong GET")
		}
		reply(w, reservation(testRef, "035", "232"))
	})
	now := time.Now()
	c.now = func() time.Time { return now }
	for i := 0; i < 2; i++ {
		r, err := c.GetReservedAccount(context.Background(), testRef)
		if err != nil || len(r.Accounts) != 2 {
			t.Fatalf("get failed: %v", err)
		}
	}
	if auths.Load() != 1 {
		t.Fatal("token not cached")
	}
	now = now.Add(time.Hour)
	if _, err := c.GetReservedAccount(context.Background(), testRef); err != nil {
		t.Fatal(err)
	}
	if auths.Load() != 2 {
		t.Fatal("token not renewed")
	}
}
func TestCreateSingleBank(t *testing.T) {
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			authReply(t, w, r)
			return
		}
		if r.Method != "POST" || r.URL.Path != reservedPath || r.Header.Get("Authorization") != "Bearer mock-token" {
			t.Error("wrong create request")
		}
		var p map[string]any
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
			return
		}
		banks, ok := p["preferredBanks"].([]any)
		if !ok || len(banks) != 1 || banks[0] != "035" || p["getAllAvailableBanks"] != false || p["bvn"] != sampleBVN || p["accountReference"] != testRef || p["contractCode"] != "1234567890" {
			t.Error("unexpected create payload")
		}
		reply(w, reservation(testRef, "035"))
	})
	if _, err := c.CreateSandboxReservedAccount(context.Background(), SandboxAccountInput{testRef, "035"}); err != nil {
		t.Fatal(err)
	}
}
func TestCreateNeverRetries(t *testing.T) {
	for _, status := range []int{401, 403, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var posts atomic.Int32
			c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/login" {
					authReply(t, w, r)
					return
				}
				posts.Add(1)
				w.WriteHeader(status)
				fmt.Fprint(w, `{"requestSuccessful":false,"responseCode":"99","responseMessage":"secret-should-not-leak"}`)
			})
			_, err := c.CreateSandboxReservedAccount(context.Background(), SandboxAccountInput{testRef, "035"})
			var api *APIError
			if !errors.As(err, &api) || api.HTTPStatus != status || strings.Contains(err.Error(), "secret-should-not-leak") || posts.Load() != 1 {
				t.Fatal("unsafe retry or error")
			}
		})
	}
}
func TestReadOnly401Retry(t *testing.T) {
	var reads, auths atomic.Int32
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			auths.Add(1)
			authReply(t, w, r)
			return
		}
		if reads.Add(1) == 1 {
			w.WriteHeader(401)
			return
		}
		reply(w, reservation(testRef, "035"))
	})
	if _, err := c.GetReservedAccount(context.Background(), testRef); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 2 || auths.Load() != 2 {
		t.Fatal("expected single refresh")
	}
}
func TestCorrelation(t *testing.T) {
	for _, change := range []func(*ReservedAccount){func(r *ReservedAccount) { r.AccountReference = "wrong" }, func(r *ReservedAccount) { r.ContractCode = "wrong" }, func(r *ReservedAccount) { r.Currency = "USD" }, func(r *ReservedAccount) { r.Accounts = nil }, func(r *ReservedAccount) { r.Accounts[0].AccountNumber = "bad" }, func(r *ReservedAccount) { r.Accounts = append(r.Accounts, r.Accounts[0]) }} {
		c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/auth/login" {
				authReply(t, w, r)
				return
			}
			v := reservation(testRef, "035")
			change(&v)
			reply(w, v)
		})
		if _, err := c.GetReservedAccount(context.Background(), testRef); !errors.Is(err, ErrInvalidResponse) {
			t.Fatal("invalid response accepted")
		}
	}
}
func TestInvalidResponseAndRedirect(t *testing.T) {
	for _, body := range []string{`not json`, `{"requestSuccessful":true,"responseCode":"0","responseBody":null}`, strings.Repeat("x", maxResponseBytes+1)} {
		c := mockClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
		if _, err := c.GetReservedAccount(context.Background(), testRef); !errors.Is(err, ErrInvalidResponse) {
			t.Fatal("malformed response accepted")
		}
	}
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Store(true) }))
	defer target.Close()
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	if _, err := c.GetReservedAccount(context.Background(), testRef); err == nil || redirected.Load() {
		t.Fatal("redirect followed")
	}
}
func TestInvalidInput(t *testing.T) {
	c, err := NewClient(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.GetReservedAccount(context.Background(), "../secret"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid reference accepted")
	}
	if _, err = c.CreateSandboxReservedAccount(context.Background(), SandboxAccountInput{"real-user-reference", "035"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("non-probe reference accepted")
	}
}
