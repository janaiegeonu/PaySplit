package beneficiaries

import "testing"

func TestHostedLookupBudgetPolicy(t *testing.T) {
	for _, v := range []struct {
		total, own int64
		want       bool
	}{{0, 0, true}, {99, 14, true}, {100, 0, false}, {15, 15, false}, {-1, 0, false}, {0, 1, false}} {
		if hostedLookupAvailable(v.total, v.own) != v.want {
			t.Fatalf("unexpected quota decision: %+v", v)
		}
	}
}
