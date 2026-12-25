package salaryaccounts

import (
	"bytes"
	"testing"
)

func TestSyntheticAccountNumber(t *testing.T) {
	for _, tc := range []struct {
		n    int64
		want string
		ok   bool
	}{
		{1, "0000000001", true}, {42, "0000000042", true}, {9999999, "0009999999", true}, {0, "", false}, {-1, "", false}, {10000000, "", false},
	} {
		got, err := syntheticAccountNumber(tc.n)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("sequence %d: got %q, err %v", tc.n, got, err)
		}
		if tc.ok && !validSyntheticAccountNumber(got) {
			t.Errorf("generated invalid reference")
		}
	}
}
func TestRejectInvalidSyntheticNumber(t *testing.T) {
	for _, number := range []string{"", "0000000000", "1000000001", "00000000x1", "000000001", "00000000011", "000000000\n"} {
		if validSyntheticAccountNumber(number) {
			t.Errorf("accepted %q", number)
		}
	}
}
func TestAccountContext(t *testing.T) {
	first := accountContext("user-1", "account-1")
	if !bytes.Equal(first, accountContext("user-1", "account-1")) {
		t.Fatal("context not deterministic")
	}
	if bytes.Equal(first, accountContext("user-2", "account-1")) || bytes.Equal(first, accountContext("user-1", "account-2")) {
		t.Fatal("context not scoped to user and account")
	}
}
func TestSimulatorEnvironment(t *testing.T) {
	for _, env := range []string{"development", "dev", "local", "test"} {
		if !simulatorEnabled(env) {
			t.Errorf("rejected %s", env)
		}
	}
	for _, env := range []string{"production", "prod", "staging", "", "live"} {
		if simulatorEnabled(env) {
			t.Errorf("accepted %s", env)
		}
	}
}
