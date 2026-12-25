package monnify

import (
	"errors"
	"strings"
	"testing"
)

func TestSandboxSecretFormats(t *testing.T) {
	for _, tc := range []struct {
		name, secret string
		valid        bool
	}{
		{"prefixed", "SK_TEST_example", true},
		{"opaque", "a1B2c3D4e5F6g7H8", true},
		{"pasted surrounding whitespace", "  opaque-example\n", true},
		{"empty", "", false},
		{"masked", "secret...", false},
		{"internal whitespace", "abc def", false},
		{"bare prefix", "SK_TEST_", false},
		{"production", "SK_PROD_example", false},
		{"live", "SK_LIVE_example", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.SecretKey = tc.secret
			client, err := NewClient(cfg)
			if tc.valid {
				if err != nil || client == nil || client.secretKey != strings.TrimSpace(tc.secret) {
					t.Fatal("valid sandbox secret format rejected")
				}
			} else if !errors.Is(err, ErrInvalidConfig) || client != nil {
				t.Fatal("invalid secret accepted")
			} else if tc.secret != "" && strings.Contains(err.Error(), tc.secret) {
				t.Fatal("credential leaked into error")
			}
		})
	}
}
