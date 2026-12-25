package salarypayments

import "testing"

func TestPayoutPlanReservePriority(t *testing.T) {
	b := testRule("beneficiary", 1, 1, ptr64(10000), nil)
	b.DestinationType = "beneficiary"
	b.PayoutBank = "044"
	b.PayoutCap = 5000
	w := testRule("wallet", 2, 2, ptr64(9000), nil)
	later := testRule("later", 3, 3, ptr64(4000), nil)
	v, e := planSplitAvailable(25000, 20000, []splitRule{later, w, b})
	if e != nil || v.Status != "processing" || v.ReservedTotal != 15000 || v.WalletTotal != 4000 || v.Remaining != 1000 || v.Allocations[0].Status != "pending_confirmation" || v.Allocations[1].Status != "skipped_insufficient_funds" {
		t.Fatal(v, e)
	}
}
func TestPayoutPlanNoFeeOverspend(t *testing.T) {
	b := testRule("beneficiary", 1, 1, ptr64(10000), nil)
	b.DestinationType = "beneficiary"
	b.PayoutBank = "044"
	b.PayoutCap = 5000
	v, e := planSplitAvailable(10000, 10000, []splitRule{b})
	if e != nil || v.ReservedTotal != 0 || v.Remaining != 10000 || v.Allocations[0].Status != "skipped_insufficient_funds" {
		t.Fatal(v, e)
	}
}
