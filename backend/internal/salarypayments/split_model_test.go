package salarypayments

import "testing"

func ptr64(v int64) *int64 { return &v }
func ptr32(v int32) *int32 { return &v }
func testRule(id string, p int16, seq int64, f *int64, b *int32) splitRule {
	r := splitRule{ID: id, Name: id, DestinationType: "wallet", DestinationID: id, DestinationName: id, Priority: p, Sequence: seq, Fixed: f, Points: b, WalletAccount: id, AllocationType: "fixed"}
	if b != nil {
		r.AllocationType = "percentage"
	}
	return r
}
func TestPlanSplitPriorityAndFunds(t *testing.T) {
	a := testRule("emergency", 1, 1, nil, ptr32(1000))
	b := testRule("family", 2, 2, ptr64(2500000), nil)
	b.DestinationType = "beneficiary"
	b.WalletAccount = ""
	c := testRule("rent", 3, 3, ptr64(50000000), nil)
	d := testRule("bills", 4, 4, nil, ptr32(1500))
	e := testRule("education", 4, 5, nil, ptr32(500))
	out, err := planSplit(30000000, []splitRule{e, d, c, b, a})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "partially_completed" || out.WalletTotal != 9000000 || out.Remaining != 21000000 || out.BeneficiaryTotal != 0 {
		t.Fatalf("wrong totals %+v", out)
	}
	want := []string{"successful", "failed", "skipped_insufficient_funds", "successful", "successful"}
	avail := []int64{30000000, 27000000, 27000000, 27000000, 22500000}
	req := []int64{3000000, 2500000, 50000000, 4500000, 1500000}
	for i, v := range out.Allocations {
		if v.Order != i+1 || v.Status != want[i] || v.AvailableBefore != avail[i] || v.Requested != req[i] {
			t.Fatalf("wrong allocation %+v", v)
		}
	}
}
func TestPlanSplitRoundingAndEmpty(t *testing.T) {
	v, e := planSplit(101, []splitRule{testRule("a", 1, 1, nil, ptr32(3333)), testRule("b", 1, 2, nil, ptr32(3333)), testRule("c", 1, 3, nil, ptr32(3333))})
	if e != nil || v.WalletTotal != 99 || v.Remaining != 2 || v.Status != "successful" {
		t.Fatal(v, e)
	}
	v, e = planSplit(1, []splitRule{testRule("a", 1, 1, nil, ptr32(1))})
	if e != nil || v.Status != "failed" || v.Remaining != 1 || v.Allocations[0].Requested != 0 {
		t.Fatal(v, e)
	}
	v, e = planSplit(123, nil)
	if e != nil || !v.NoApplicableRules || v.Remaining != 123 || v.Status != "successful" {
		t.Fatal(v, e)
	}
}
func TestPlanSplitInvalid(t *testing.T) {
	r := testRule("a", 1, 1, nil, ptr32(10001))
	if _, e := planSplit(100, []splitRule{r}); e == nil {
		t.Fatal("invalid percent")
	}
	r.Points = ptr32(100)
	r.Fixed = ptr64(2)
	if _, e := planSplit(100, []splitRule{r}); e == nil {
		t.Fatal("mixed allocation")
	}
	r.Fixed = nil
	if _, e := planSplit(100, []splitRule{r, r}); e == nil {
		t.Fatal("duplicate")
	}
	if _, e := planSplit(MaxPayinKobo+1, nil); e == nil {
		t.Fatal("oversize")
	}
}
func TestPlanSplitMissingWalletAndFullBalance(t *testing.T) {
	a := testRule("a", 1, 1, ptr64(100), nil)
	a.WalletAccount = ""
	b := testRule("b", 2, 2, ptr64(100), nil)
	c := testRule("c", 3, 3, ptr64(1), nil)
	v, e := planSplit(100, []splitRule{a, b, c})
	if e != nil || v.Remaining != 0 || v.WalletTotal != 100 || v.Allocations[0].Status != "failed" || v.Allocations[2].Status != "skipped_insufficient_funds" {
		t.Fatal(v, e)
	}
}
