package monnify

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Operator-only read-only test. The existing reservation is not attached to
// a PaySplit user; no account creation, payment initiation or credit occurs.
func TestSandboxDepositReadOnly(t *testing.T) {
	if os.Getenv("MONNIFY_PAYMENT_DIAGNOSTIC") != "1" {
		t.Skip("opt-in sandbox deposit probe")
	}
	reference := os.Getenv("MONNIFY_PROBE_REFERENCE")
	if !strings.HasPrefix(reference, "paysplit-probe-") {
		t.Fatal("isolated probe reference required")
	}
	var expected Kobo
	if err := json.Unmarshal([]byte(os.Getenv("MONNIFY_EXPECTED_NAIRA")), &expected); err != nil || expected <= 0 {
		t.Fatal("valid positive expected NGN amount required")
	}
	c, err := NewClient(Config{Environment: "sandbox", BaseURL: sandboxBaseURL, APIKey: os.Getenv("MONNIFY_API_KEY"), SecretKey: os.Getenv("MONNIFY_SECRET_KEY"), ContractCode: os.Getenv("MONNIFY_CONTRACT_CODE")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	r, err := c.GetReservedAccount(ctx, reference)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.GetTransaction(ctx, os.Getenv("MONNIFY_TRANSACTION_REFERENCE"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Transaction status=%s currency=%s method=%s", p.Status, p.Currency, p.Method)
	if p.AmountPaid != nil {
		t.Logf("Amount paid (kobo)=%d", *p.AmountPaid)
	}
	if p.SettlementAmount != nil {
		t.Logf("Reported settlement amount (kobo)=%d", *p.SettlementAmount)
	} else {
		t.Log("Reported settlement amount unavailable")
	}
	e, err := CheckProbeDeposit(p, r, os.Getenv("MONNIFY_PROBE_BANK"), expected)
	if err != nil {
		t.Fatal("provider association conflicts with selected probe account or invalid input")
	}
	t.Logf("Paid amount matches=%t; reserved reference matches=%t; destination matches=%t", e.PaidAmountMatches, e.ProductMatches, e.DestinationMatches)
	if !e.PaidAmountMatches {
		t.Fatal("paid sandbox transfer with expected amount not confirmed")
	}
	if !e.ProductMatches || !e.DestinationMatches {
		t.Log("Payment verified, but complete destination association evidence is unavailable; do not credit a ledger.")
	}
	t.Log("No PaySplit account or balance changed.")
}
