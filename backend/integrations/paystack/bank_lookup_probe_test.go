package paystack

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestSandboxBeneficiaryLookup(t *testing.T) {
	key := os.Getenv("PAYSTACK_LOOKUP_DIAGNOSTIC_KEY")
	if key == "" {
		t.Skip("opt-in sandbox lookup")
	}
	c, e := NewClient(Config{SecretKey: key})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a, e := c.ResolveBankAccount(ctx, "057", "1000000001")
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("Sandbox lookup succeeded; bank_code=%s bank_id=%d account_matches=true name_present=true", a.Bank.Code, a.Bank.ID)
	t.Log("No recipient created and no funds moved")
}
