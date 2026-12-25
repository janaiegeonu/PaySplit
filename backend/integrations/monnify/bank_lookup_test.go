package monnify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBankDirectory(t *testing.T) {
	for _, tc := range []struct {
		name  string
		banks []Bank
		valid bool
	}{
		{"sorted and deduplicated", []Bank{{"058", "GTBank"}, {"035", "Wema"}, {"058", "GTBank"}}, true},
		{"conflicting code", []Bank{{"035", "Wema"}, {"035", "Different"}}, false},
		{"invalid code", []Bank{{"bad", "Test"}}, false},
		{"empty name", []Bank{{"035", " "}}, false},
		{"empty directory", []Bank{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/login" {
					authReply(t, w, r)
					return
				}
				if r.URL.Path != "/api/v1/banks" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer mock-token" {
					t.Error("unexpected directory request")
				}
				reply(w, tc.banks)
			})
			banks, err := c.ListBanks(context.Background())
			if !tc.valid {
				if !errors.Is(err, ErrInvalidResponse) {
					t.Fatalf("expected invalid directory: %v", err)
				}
				return
			}
			if err != nil || len(banks) != 2 || banks[0].Code != "058" || banks[1].Code != "035" {
				t.Fatalf("unexpected directory: %v", err)
			}
		})
	}
}

func TestResolveBankAccount(t *testing.T) {
	for _, tc := range []struct {
		name, number, code, holder string
		valid                      bool
	}{
		{"matching", "0123456789", "058", "John Doe", true},
		{"wrong account", "0123456780", "058", "John Doe", false},
		{"wrong bank", "0123456789", "035", "John Doe", false},
		{"empty holder", "0123456789", "058", "", false},
		{"control characters", "0123456789", "058", "John\nDoe", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/auth/login":
					authReply(t, w, r)
				case "/api/v1/banks":
					reply(w, []Bank{{"058", "GTBank"}})
				case "/api/v2/disbursements/account/validate":
					if r.Method != "GET" || r.URL.Query().Get("accountNumber") != "0123456789" || r.URL.Query().Get("bankCode") != "058" || r.Header.Get("Authorization") != "Bearer mock-token" {
						t.Error("incorrect enquiry request")
					}
					reply(w, map[string]string{"accountNumber": tc.number, "accountName": tc.holder, "bankCode": tc.code})
				default:
					t.Error("unexpected endpoint")
					w.WriteHeader(404)
				}
			})
			a, err := c.ResolveBankAccount(context.Background(), "058", "0123456789")
			if !tc.valid {
				if !errors.Is(err, ErrInvalidResponse) || a != nil {
					t.Fatal("incorrect evidence accepted")
				}
				return
			}
			if err != nil || a.BankName != "GTBank" || a.AccountName != "John Doe" || a.AccountNumber != "0123456789" {
				t.Fatalf("enquiry failed: %v", err)
			}
			raw, err := json.Marshal(a)
			if err != nil || strings.Contains(string(raw), "0123456789") {
				t.Fatal("full account number serialized")
			}
		})
	}
}

func TestLookupRejectsInvalidInputs(t *testing.T) {
	var requests atomic.Int32
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) { requests.Add(1); w.WriteHeader(500) })
	for _, p := range [][2]string{{"058", "123"}, {"058", "0000000000"}, {"058", "012345678x"}, {"58", "0123456789"}, {"058&x=1", "0123456789"}} {
		if _, err := c.ResolveBankAccount(context.Background(), p[0], p[1]); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid input accepted")
		}
	}
	if requests.Load() != 0 {
		t.Fatal("invalid input reached provider")
	}
}

func TestLookupUnsupportedBank(t *testing.T) {
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			authReply(t, w, r)
			return
		}
		if r.URL.Path != "/api/v1/banks" {
			t.Error("unsupported bank reached enquiry")
		}
		reply(w, []Bank{{"058", "GTBank"}})
	})
	if _, err := c.ResolveBankAccount(context.Background(), "035", "0123456789"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("unsupported bank accepted")
	}
}

func TestBankLookup401Retry(t *testing.T) {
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
		reply(w, []Bank{{"058", "GTBank"}})
	})
	if _, err := c.ListBanks(context.Background()); err != nil || reads.Load() != 2 || auths.Load() != 2 {
		t.Fatalf("retry failed: %v", err)
	}
}
