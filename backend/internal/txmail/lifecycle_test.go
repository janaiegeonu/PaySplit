package txmail

import (
	"strings"
	"testing"
	"time"
)

func TestLifecycleContent(t *testing.T) {
	id := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	now := time.Now()
	wat := time.FixedZone("WAT", 3600)
	month := time.Date(2025, 11, 1, 0, 0, 0, 0, wat)
	good := []Event{
		{Key: "welcome:" + id, Kind: "welcome", Status: "verified", OccurredAt: now},
		{Key: "kyc:" + id + ":approved", Kind: "verification_result", Status: "approved", OccurredAt: now},
		{Key: "kyc:" + id + ":action_required", Kind: "verification_result", Status: "action_required", OccurredAt: now},
		{Key: "kyc:" + id + ":rejected", Kind: "verification_result", Status: "rejected", OccurredAt: now},
		{Key: "monthly:2025-11", Kind: "monthly_summary", Status: "closed", OccurredAt: month.AddDate(0, 1, 0), Reference: "2025-11", SalaryTotal: 30000000, Amount: 10000000, ExecutionCount: 2, AlertCount: 1},
	}
	for _, e := range good {
		c, err := ContentFor(e)
		if err != nil || c.Title == "" {
			t.Fatal(e.Kind, err)
		}
		if _, err = Message("sender@example.com", "tester@example.com", e); err != nil {
			t.Fatal(err)
		}
	}
	c, _ := ContentFor(good[4])
	if c.Period != "November 2025" || c.SalaryTotal != "NGN 300,000.00" || c.Amount != "NGN 100,000.00" || c.ExecutionCount != "2" || c.AlertCount != "1" {
		t.Fatal(c)
	}
	c, _ = ContentFor(good[1])
	if !strings.Contains(c.Body, "not approval for real-money") {
		t.Fatal(c)
	}
	bad := []Event{good[0], good[1], good[4], good[4], good[4], good[4]}
	bad[0].Status = "pending"
	bad[1].Status = "rejected"
	bad[2].OccurredAt = month
	bad[3].Reference = "2025-12"
	bad[4].SalaryTotal = -1
	bad[5].Reference = "2099-01"
	bad[5].Key = "monthly:2099-01"
	bad[5].OccurredAt = time.Date(2099, 2, 1, 0, 0, 0, 0, wat)
	for _, e := range bad {
		if _, err := ContentFor(e); err == nil {
			t.Fatal("invalid event accepted", e)
		}
	}
}
