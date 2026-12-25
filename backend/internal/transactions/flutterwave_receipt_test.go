package transactions

import (
	"testing"
	"time"
)

func TestProviderOriginReceiptEligibility(t *testing.T) {
	provider, env, posted, id := "flutterwave", "sandbox", "posted", "fixture-journal"
	now := time.Now()
	record := Record{Amount: 30000000, Fee: 420000, Currency: "NGN", Type: "salary_credit", Status: "succeeded", Provider: &provider, Environment: &env, CompletedAt: &now, JournalID: &id, JournalStatus: &posted, PostedAt: &now}
	if err := record.prepare(); err != nil || !record.ReceiptAvailable || !record.Simulated {
		t.Fatalf("provider sandbox receipt not eligible: %v", err)
	}
	env = "live"
	if err := record.prepare(); err != nil || record.ReceiptAvailable || record.Simulated {
		t.Fatal("live receipt incorrectly allowed")
	}
	env = "sandbox"
	posted = "draft"
	if err := record.prepare(); err != nil || record.ReceiptAvailable {
		t.Fatal("draft receipt incorrectly allowed")
	}
	posted = "posted"
	provider = "local_sandbox"
	if err := record.prepare(); err != nil || record.ReceiptAvailable {
		t.Fatal("unexpected local provider origin")
	}
}
