package txmail

import (
	"encoding/base64"
	"net/mail"
	"strings"
	"testing"
)

func TestAdminRecoveryMessage(t *testing.T) {
	raw := "psadm_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	m, e := AdminRecoveryMessage("sender@example.invalid", "admin@example.invalid", raw, false)
	if e != nil {
		t.Fatal(e)
	}
	p, e := mail.ReadMessage(strings.NewReader(string(m)))
	if e != nil || !strings.Contains(p.Header.Get("Subject"), "admin password") {
		t.Fatal("invalid admin MIME")
	}
	if _, e = AdminRecoveryMessage("sender@example.invalid", "admin@example.invalid", "invalid", false); e == nil {
		t.Fatal("invalid token accepted")
	}
	if _, e = AdminRecoveryMessage("sender@example.invalid", "admin@example.invalid", raw, true); e == nil {
		t.Fatal("token in confirmation accepted")
	}
	if _, e = AdminRecoveryMessage("sender@example.invalid", "admin@example.invalid", "", true); e != nil {
		t.Fatal(e)
	}
}
