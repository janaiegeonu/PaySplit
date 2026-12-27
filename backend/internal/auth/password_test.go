package auth

import (
	"strings"
	"testing"
)

func TestHashPasswordAndVerify(t *testing.T) {
	password := "MyVeryStrongPassword2026!"

	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("failed to hash password: %v", err)
	}

	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("expected Argon2id hash, got %s", hash)
	}

	if !VerifyPassword(password, hash) {
		t.Fatal("expected correct password to verify")
	}

	if VerifyPassword("WrongPassword2026!", hash) {
		t.Fatal("incorrect password should not verify")
	}
}

func TestHashPasswordRejectsShortPassword(t *testing.T) {
	_, err := HashPassword("short")

	if err == nil {
		t.Fatal("expected short password to be rejected")
	}
}

func TestVerifyPasswordRejectsMalformedHash(t *testing.T) {
	tests := []string{
		"",
		"invalid",
		"$bcrypt$invalid$hash",
		"$argon2id$v=19$invalid$salt$hash",
	}

	for _, hash := range tests {
		if VerifyPassword("SomeStrongPassword2026!", hash) {
			t.Fatalf("malformed hash should not verify: %q", hash)
		}
	}
}

func TestEightCharacterPasswordBoundary(t *testing.T) {
	for _, s := range []string{"Aa1!bcde", "abcdefgh", strings.Repeat("é", 8)} {
		if err := validatePassword(s); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"abcdefg", strings.Repeat("é", 7)} {
		if validatePassword(s) == nil {
			t.Fatal("short password accepted")
		}
	}
}
