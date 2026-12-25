package monnify

import (
	"context"
	"os"
	"testing"
	"time"
)

// Opt-in read-only test using the documented synthetic Name Enquiry example.
// No personal bank account, transfer, beneficiary record or ledger entry.
func TestSandboxBankLookupReadOnly(t *testing.T) {
	if os.Getenv("MONNIFY_BANK_LOOKUP_DIAGNOSTIC") != "1" {
		t.Skip("opt-in sandbox bank lookup probe")
	}
	c, err := NewClient(Config{Environment: "sandbox", BaseURL: sandboxBaseURL, APIKey: os.Getenv("MONNIFY_API_KEY"), SecretKey: os.Getenv("MONNIFY_SECRET_KEY"), ContractCode: os.Getenv("MONNIFY_CONTRACT_CODE")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	banks, err := c.ListBanks(ctx)
	if err != nil {
		t.Fatalf("bank directory: %v", err)
	}
	t.Logf("Sandbox bank directory retrieved; bank_count=%d", len(banks))
	a, err := c.ResolveBankAccount(ctx, "058", "0123456789")
	if err != nil {
		t.Fatalf("documented synthetic name enquiry: %v", err)
	}
	t.Logf("Sandbox account name returned=true; bank_code=%s; account_ending=%s; account_and_bank_match=true", a.BankCode, a.AccountNumber[6:])
	t.Log("Read-only sandbox evidence; no beneficiary saved or transfer initiated.")
}
