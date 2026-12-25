package transactions

import (
	"testing"
	"time"
)

func TestPayoutReceiptRequiresPostedSuccess(t *testing.T) {
	provider, environment, posted, id, ref := "flutterwave", "sandbox", "posted", "fixture-journal", "123"
	kind := "beneficiary_settlement"
	now := time.Now()
	r := Record{Amount: 10000, Fee: 1075, Currency: "NGN", Type: "beneficiary_transfer", Status: "succeeded", Provider: &provider, Environment: &environment, ProviderReference: &ref, CompletedAt: &now, JournalID: &id, JournalType: &kind, JournalStatus: &posted, PostedAt: &now}
	if e := r.prepare(); e != nil || !r.ReceiptAvailable {
		t.Fatal(e, r)
	}
	r.Status = "processing"
	if e := r.prepare(); e != nil || r.ReceiptAvailable {
		t.Fatal("pending receipt")
	}
	r.Status = "succeeded"
	r.Type = "beneficiary_reservation"
	if e := r.prepare(); e != nil || r.ReceiptAvailable {
		t.Fatal("reservation receipt")
	}
}
