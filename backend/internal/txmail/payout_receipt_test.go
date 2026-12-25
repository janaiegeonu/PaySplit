package txmail

import (
	"testing"
	"time"
)

func TestPayoutReceiptOnlyConfirmed(t *testing.T) {
	const id = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	e := Event{Key: "beneficiary:" + id, Kind: "beneficiary_receipt", Status: "succeeded", Amount: 10000, OccurredAt: time.Now(), Reference: "flw-payout-" + id}
	if _, err := Message("sender@example.com", "recipient@example.com", e); err != nil {
		t.Fatal(err)
	}
	e.Status = "pending"
	if _, err := ContentFor(e); err == nil {
		t.Fatal("pending payout receipt accepted")
	}
	e.Status = "succeeded"
	e.Reference = "wrong"
	if _, err := ContentFor(e); err == nil {
		t.Fatal("mismatched reference accepted")
	}
}
