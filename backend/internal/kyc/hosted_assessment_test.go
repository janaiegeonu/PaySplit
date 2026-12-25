package kyc

import "testing"

func TestHostedAttemptBudget(t *testing.T) {
	for _, c := range []struct {
		total, own int64
		want       bool
	}{{0, 0, true}, {19, 2, true}, {20, 0, false}, {3, 3, false}, {21, 2, false}, {-1, 0, false}, {1, 2, false}} {
		if hostedAttemptAvailable(c.total, c.own) != c.want {
			t.Fatalf("quota: %+v", c)
		}
	}
}
