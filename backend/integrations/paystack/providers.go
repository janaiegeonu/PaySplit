package paystack

import (
	"context"
	"strings"
)

// BankProvider describes a provider advertised by Paystack's DVA endpoint.
// A listed provider is not proof that a merchant can provision an account.
type BankProvider struct {
	ProviderSlug string `json:"provider_slug"`
	BankID       int64  `json:"bank_id"`
	BankName     string `json:"bank_name"`
	ID           int64  `json:"id"`
}

// ListProviders is read-only. It never creates a customer or virtual account.
func (c *Client) ListProviders(ctx context.Context) ([]BankProvider, error) {
	var providers []BankProvider
	if err := c.get(ctx, "/dedicated_account/available_providers", &providers); err != nil {
		return nil, err
	}
	for _, p := range providers {
		if strings.TrimSpace(p.ProviderSlug) == "" || strings.TrimSpace(p.BankName) == "" || p.BankID <= 0 || p.ID <= 0 {
			return nil, ErrInvalidResponse
		}
	}
	return providers, nil
}

// HasTestBank reports whether the response explicitly lists test-bank.
// Absence does not establish that test DVA creation is unavailable.
func HasTestBank(providers []BankProvider) bool {
	for _, p := range providers {
		if p.ProviderSlug == "test-bank" {
			return true
		}
	}
	return false
}
