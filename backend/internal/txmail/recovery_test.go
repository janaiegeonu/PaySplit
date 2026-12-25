package txmail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
)

func TestRecoveryMessage(t *testing.T) {
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	m, e := RecoveryMessage("sender@example.invalid", "recipient@example.invalid", token, false)
	if e != nil {
		t.Fatal(e)
	}
	msg, e := mail.ReadMessage(bytes.NewReader(m))
	if e != nil {
		t.Fatal(e)
	}
	_, params, e := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if e != nil {
		t.Fatal(e)
	}
	part, e := multipart.NewReader(msg.Body, params["boundary"]).NextRawPart()
	if e != nil {
		t.Fatal(e)
	}
	plain, e := io.ReadAll(quotedprintable.NewReader(part))
	if e != nil || !strings.Contains(string(plain), recoveryPage+"#token="+token) {
		t.Fatal("missing recovery link", e)
	}
	if _, e = RecoveryMessage("sender@example.invalid", "recipient@example.invalid", "bad", false); e == nil {
		t.Fatal("invalid token accepted")
	}
	if _, e = RecoveryMessage("sender@example.invalid", "recipient@example.invalid", token, true); e == nil {
		t.Fatal("token leaked into reset notice")
	}
	if _, e = RecoveryMessage("sender@example.invalid", "recipient@example.invalid", "", true); e != nil {
		t.Fatal(e)
	}
}
