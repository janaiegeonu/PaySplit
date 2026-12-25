package salarypayments

import "testing"

func TestValidate(t *testing.T) {
	for _, c := range []struct {
		ref string
		n   int64
		ok  bool
	}{{"sim-demo-1", 30000000, true}, {"sim-a", 1, true}, {"sim-a", MaxPayinKobo, true}, {"sim-a", 0, false}, {"sim-a", -1, false}, {"sim-a", MaxPayinKobo + 1, false}, {"live-abc", 100, false}, {"sim-", 100, false}, {"sim-a b", 100, false}} {
		if (Validate(c.ref, c.n) == nil) != c.ok {
			t.Fatalf("unexpected validation for %q", c.ref)
		}
	}
}
func TestEnvironment(t *testing.T) {
	if !AllowedEnvironment("development") || !AllowedDatabase("localhost", "paysplit_dev") || !AllowedDatabase("/var/run/postgresql", "paysplit_test") || AllowedEnvironment("production") || AllowedDatabase("remote.example", "paysplit_dev") || AllowedDatabase("localhost", "production") || AllowedDatabase("/var/run/postgresql_other", "paysplit_dev") {
		t.Fatal("unsafe environment policy")
	}
}
