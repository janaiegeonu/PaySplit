package admin

import (
	"context"
	"testing"
)

func TestHostedPasswordResetRejectsMissingPool(t *testing.T) {
	if _, err := ResetHostedPassword(context.Background(), nil, "hosted_customer", "operator@example.invalid", "valid-long-password"); err == nil {
		t.Fatal("reset accepted without dedicated assessment database")
	}
}

func TestAdminEightCharacterBoundary(t *testing.T) {
	if !ValidPassword("Aa1!bcde") || ValidPassword("Aa1!bcd") || ValidPassword("éééé") || !ValidPassword("éééééééé") {
		t.Fatal("incorrect administrator password boundary")
	}
}
