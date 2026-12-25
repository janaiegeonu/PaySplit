package monnify

import (
	"context"
	"os"
	"testing"
	"time"
)

// Opt-in and read-only. No account creation, even when enabled.
func TestSandboxReservedAccountReadOnly(t *testing.T) {
	if os.Getenv("MONNIFY_DIAGNOSTIC") != "1" {
		t.Skip("set MONNIFY_DIAGNOSTIC=1 for external read-only test")
	}
	c, err := NewClient(Config{Environment: "sandbox", BaseURL: sandboxBaseURL, APIKey: os.Getenv("MONNIFY_API_KEY"), SecretKey: os.Getenv("MONNIFY_SECRET_KEY"), ContractCode: os.Getenv("MONNIFY_CONTRACT_CODE")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	r, err := c.GetReservedAccount(ctx, os.Getenv("MONNIFY_PROBE_REFERENCE"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Reservation retrieved; status=%s currency=%s bank_count=%d", r.Status, r.Currency, len(r.Accounts))
	for _, a := range r.Accounts {
		t.Logf("Bank code=%s, account ending=%s", a.BankCode, a.AccountNumber[6:])
	}
	if r.Status != "ACTIVE" {
		t.Fatal("reservation not active")
	}
}
