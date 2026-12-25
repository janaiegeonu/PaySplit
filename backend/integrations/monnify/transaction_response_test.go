package monnify

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestDocumentedTransactionResponse(t *testing.T) {
	for _, tc := range []struct {
		name        string
		change      func(map[string]any)
		valid       bool
		destination bool
	}{
		{"documented_reserved_account", func(m map[string]any) {
			delete(m, "currencyCode")
			m["currency"] = "NGN"
			m["accountDetails"] = map[string]any{"bankCode": "232", "accountNumber": "9999999999", "destinationBankCode": "035", "destinationAccountNumber": "0000000001"}
			m["accountPayments"] = []any{m["accountDetails"]}
		}, true, true},
		{"payments_only", func(m map[string]any) {
			m["accountPayments"] = []any{map[string]any{"destinationBankCode": "035", "destinationAccountNumber": "0000000001"}}
		}, true, true},
		{"sender_not_destination", func(m map[string]any) {
			m["accountDetails"] = map[string]any{"bankCode": "035", "accountNumber": "0000000001"}
		}, true, false},
		{"legacy_destination", func(m map[string]any) {
			m["destinationAccountInformation"] = map[string]any{"bankCode": "035", "accountNumber": "0000000001"}
		}, true, true},
		{"conflicting_currency", func(m map[string]any) { m["currency"] = "USD" }, false, false},
		{"missing_currency", func(m map[string]any) { delete(m, "currencyCode") }, false, false},
		{"wrong_alias_currency", func(m map[string]any) { delete(m, "currencyCode"); m["currency"] = "USD" }, false, false},
		{"conflicting_destination", func(m map[string]any) {
			m["accountDetails"] = map[string]any{"destinationBankCode": "035"}
			m["accountPayments"] = []any{map[string]any{"destinationBankCode": "232"}}
		}, false, false},
		{"conflicting_destination_number", func(m map[string]any) {
			m["destinationAccountInformation"] = map[string]any{"accountNumber": "0000000002"}
			m["accountDetails"] = map[string]any{"destinationAccountNumber": "0000000001"}
		}, false, false},
		{"malformed_details", func(m map[string]any) { m["accountDetails"] = "invalid" }, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/login" {
					authReply(t, w, r)
					return
				}
				m := paymentFixture()
				tc.change(m)
				reply(w, m)
			})
			p, err := c.GetTransaction(context.Background(), paymentTestRef)
			if !tc.valid {
				if !errors.Is(err, ErrInvalidResponse) {
					t.Fatalf("expected invalid response, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p.Currency != "NGN" {
				t.Fatal("currency not normalized")
			}
			if tc.destination {
				if p.Destination == nil || p.Destination.BankCode != "035" || p.Destination.AccountNumber != "0000000001" {
					t.Fatal("wrong normalized destination")
				}
			} else if p.Destination != nil {
				t.Fatal("sender mistaken for destination")
			}
		})
	}
}
