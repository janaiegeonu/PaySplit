package txmail

import (
	"strings"
	"testing"
	"time"
)

func TestHostedDeliveryPolicy(t *testing.T) {
	now := time.Now()
	cutoff := now.Add(-time.Hour).UTC().Format(time.RFC3339)
	if a, _, e := HostedDeliveryConfig("0", "", "", now); e != nil || len(a) != 0 {
		t.Fatal("disabled worker refused")
	}
	if a, _, e := HostedDeliveryConfig("1", "Tester@example.com,tester@example.com,second@example.com", cutoff, now); e != nil || len(a) != 2 || a[0] != "tester@example.com" {
		t.Fatal("recipient scope failed")
	}
	for _, c := range [][3]string{{"true", "tester@example.com", cutoff}, {"1", "*", cutoff}, {"1", "tester@example.com", ""}, {"1", "tester@example.com", now.Add(time.Hour).Format(time.RFC3339)}} {
		if _, _, e := HostedDeliveryConfig(c[0], c[1], c[2], now); e == nil {
			t.Fatal("invalid worker configuration accepted")
		}
	}
}
func TestHostedContent(t *testing.T) {
	id := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	now := time.Now()
	for _, c := range []Event{{Key: "welcome:" + id, Kind: "welcome", Status: "verified", OccurredAt: now}, {Key: "salary:" + id, Kind: "salary_received", Status: "confirmed", Amount: 15000000, OccurredAt: now}, {Key: "beneficiary:" + id, Kind: "beneficiary_receipt", Status: "succeeded", Amount: 3000000, Reference: "flw-payout-" + id, OccurredAt: now}} {
		sub, html, e := HostedContent(c)
		if e != nil || !strings.HasPrefix(sub, "[Sandbox]") || !strings.Contains(html, "NO REAL FUNDS") || strings.Contains(html, "cid:") || strings.Contains(html, "ZgotmplZ") {
			t.Fatal("invalid hosted template", c.Kind, e)
		}
	}
	if _, _, e := HostedContent(Event{Key: "beneficiary:" + id, Kind: "beneficiary_receipt", Status: "pending", Amount: 100, OccurredAt: now}); e == nil {
		t.Fatal("pending payout accepted as receipt")
	}
}
