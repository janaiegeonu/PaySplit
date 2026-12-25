package admin

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminSecurityPolicy(t *testing.T) {
	for _, c := range []struct {
		body string
		ok   bool
	}{{`{"newPassword":"Abc!1234","confirmPassword":"Abc!1234","confirm":true}`, true}, {`{"newPassword":"short","confirmPassword":"short","confirm":true}`, false}, {`{"newPassword":"Abc!1234","confirmPassword":"different","confirm":true}`, false}, {`{"newPassword":"Abc!1234","confirmPassword":"Abc!1234","confirm":false}`, false}, {`{"role":"owner"}`, false}, {`{} {}`, false}} {
		r := httptest.NewRequest("POST", "http://localhost/", strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		v, ok := decodeSecurity(httptest.NewRecorder(), r)
		if (ok && newAdminPasswordOK(v)) != c.ok {
			t.Fatal("unexpected policy decision")
		}
	}
	raw, e := newToken()
	if e != nil || !validAdminResetToken(raw) || validAdminResetToken("customer-session") || validAdminResetToken(raw+"x") {
		t.Fatal("token validation failed")
	}
	b := securityBudget{}
	for i := 0; i < 10; i++ {
		if !b.allow() {
			t.Fatal("early throttle")
		}
	}
	if b.allow() {
		t.Fatal("throttle failed")
	}
}
