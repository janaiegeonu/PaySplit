package auth

import "testing"

func TestGoogleOAuthClaims(t *testing.T) {
	for _, v := range []struct {
		email, hd      string
		verified, want bool
	}{
		{"name@gmail.com", "", true, true}, {"name@example.com", "example.com", true, true}, {"name@example.com", "", true, false}, {"name@gmail.com", "", false, false}, {"bad email@gmail.com", "", true, false}, {"Name <name@gmail.com>", "", true, false},
	} {
		if got := googleClaimsAllowed(googleClaims{Email: v.email, Verified: v.verified, HostedDomain: v.hd}); got != v.want {
			t.Errorf("claim decision for %q: %v", v.email, got)
		}
	}
	a, e := googleRandom()
	if e != nil || len(a) != 43 {
		t.Fatal("invalid generated value")
	}
	b, e := googleRandom()
	if e != nil || googleEqual(a, b) || !googleEqual(a, a) || googleEqual("", "") {
		t.Fatal("unexpected random/equality behavior")
	}
}
