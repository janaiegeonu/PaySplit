package auth

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecoveryPolicy(t *testing.T) {
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	if !recoveryTokenValid(token) || recoveryTokenValid(token+"=") || recoveryTokenValid(" "+token) {
		t.Fatal("token encoding")
	}
	v := recoveryReset{Token: token, NewPassword: "StrongSynthetic!234", ConfirmPassword: "StrongSynthetic!234", Confirm: true}
	if !recoveryResetValid(v) {
		t.Fatal("valid input")
	}
	v.Confirm = false
	if recoveryResetValid(v) {
		t.Fatal("missing confirmation")
	}
	if recoveryFingerprint("first") == recoveryFingerprint("second") {
		t.Fatal("fingerprint")
	}
	b := recoveryBudget{}
	now := time.Now()
	for i := 0; i < 30; i++ {
		if !b.allow(now) {
			t.Fatal("early rate limit")
		}
	}
	if b.allow(now) || !b.allow(now.Add(time.Minute)) {
		t.Fatal("rate limit")
	}
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"email":"test@example.invalid","userId":"other"}`))
	if recoveryDecode(httptest.NewRecorder(), req, &recoveryRequest{}) == nil {
		t.Fatal("unknown field")
	}
}
