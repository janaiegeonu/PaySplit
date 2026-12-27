package auth

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPasswordChangePolicy(t *testing.T) {
	for _, s := range []string{"Strong-Password42!", "Password1234!", "Aa1!bcde"} {
		if !passwordChangeValid(s) {
			t.Fatal("valid password rejected")
		}
	}
	for _, s := range []string{"Aa1!bcd", "lowercase123!", "UPPERCASE123!", "NoNumberHere!", "NoSymbol12345", " Leading123!", "Contains\n123!Aa", strings.Repeat("Aa1!", 19)} {
		if passwordChangeValid(s) {
			t.Fatal("invalid password accepted")
		}
	}
}
func TestPasswordChangeRequest(t *testing.T) {
	for _, s := range []string{`{"currentPassword":"Old-Password1!","newPassword":"New-Password2!","confirmPassword":"New-Password2!","confirm":true,"userId":"other"}`, `{"currentPassword":"Old-Password1!","newPassword":"New-Password2!","confirmPassword":"New-Password2!","confirm":false}`, `{"currentPassword":"Old-Password1!","newPassword":"New-Password2!","confirmPassword":"wrong","confirm":true}`, `{"currentPassword":"Old-Password1!","newPassword":"Old-Password1!","confirmPassword":"Old-Password1!","confirm":true}`, `{} {}`} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(s))
		if _, e := decodePasswordChange(httptest.NewRecorder(), r); e == nil {
			t.Fatal("invalid request accepted")
		}
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"currentPassword":"Old-Password1!","newPassword":"New-Password2!","confirmPassword":"New-Password2!","confirm":true}`))
	if _, e := decodePasswordChange(httptest.NewRecorder(), r); e != nil {
		t.Fatal(e)
	}
}
