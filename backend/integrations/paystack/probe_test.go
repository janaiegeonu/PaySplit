package paystack

import (
	"context"
	"os"
	"testing"
	"time"
)

// Opt-in real sandbox read-only request. Normal regression tests skip it.
func TestSandboxProviderAvailability(t *testing.T) {
	key := os.Getenv("PAYSTACK_DIAGNOSTIC_KEY")
	if key == "" {
		t.Skip("Set PAYSTACK_DIAGNOSTIC_KEY to run the read-only sandbox probe")
	}
	c, err := NewClient(Config{SecretKey: key})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	providers, err := c.ListProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Provider API accessible: true")
	t.Logf("Provider count: %d", len(providers))
	for _, p := range providers {
		t.Logf("Provider slug: %q; bank: %q", p.ProviderSlug, p.BankName)
	}
	t.Logf("Test bank explicitly listed: %t", HasTestBank(providers))
	t.Log("Account creation permission remains untested.")
}
