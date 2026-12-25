package salarypayments

import "testing"

func TestFlutterwaveGrossBasisNetFunding(t *testing.T) {
	a := testRule("ten-percent", 1, 1, nil, ptr32(1000))
	b := testRule("gross-remaining", 2, 2, ptr64(27000000), nil)
	c := testRule("last", 3, 3, ptr64(100), nil)
	r, e := planSplitAvailable(30000000, 29580000, []splitRule{a, b, c})
	if e != nil || r.PercentageBasis != 30000000 || r.SalaryAmount != 29580000 || r.Allocations[0].Requested != 3000000 || r.Allocations[1].Status != "skipped_insufficient_funds" || r.WalletTotal != 3000100 || r.Remaining != 26579900 {
		t.Fatalf("unexpected fee-aware plan: %+v %v", r, e)
	}
	if _, e = planSplitAvailable(100, 101, nil); e == nil {
		t.Fatal("oversettlement accepted")
	}
}
