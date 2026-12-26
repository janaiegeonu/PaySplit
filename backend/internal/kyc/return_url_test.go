package kyc

import "testing"

func TestHostedReturnURL(t *testing.T) {
	got, err := hostedReturnURL("https://paysplit.example.com")
	if err != nil || got != "https://paysplit.example.com/onboarding.html?kyc_return=1" {
		t.Fatalf("unexpected return: %q %v", got, err)
	}
	for _, v := range []string{"", "http://paysplit.example.com", "https://paysplit.example.com/", "https://paysplit.example.com?next=evil", "https://paysplit.example.com?", "https://paysplit.example.com#evil", "https://user@paysplit.example.com", "https://paysplit.example.com:444", "//paysplit.example.com", "https://localhost"} {
		if _, err := hostedReturnURL(v); err == nil {
			t.Errorf("accepted invalid origin %q", v)
		}
	}
}
