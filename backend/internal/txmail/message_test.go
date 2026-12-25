package txmail

import (
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestMessage(t *testing.T) {
	e := Event{Key: "salary:aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", Kind: "salary_received", Status: "confirmed", Amount: 30000000, OccurredAt: time.Now()}
	b, err := Message("sender@example.com", "test@example.com", e)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(m.Body, params["boundary"])
	textPart, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	p, err := io.ReadAll(textPart)
	if err != nil || !strings.Contains(string(p), "NGN 300,000.00") || !strings.Contains(string(p), "No real funds") {
		t.Fatal("missing evidence")
	}
	e.Status = "pending"
	if _, err = Message("sender@example.com", "test@example.com", e); err == nil {
		t.Fatal("pending accepted")
	}
	if _, err = Mailbox("a@example.com\r\nBcc: x@example.com"); err == nil {
		t.Fatal("header injection")
	}
}
func TestTypes(t *testing.T) {
	for _, tc := range []Event{{Key: "allocation:aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", Kind: "allocation_alert", Status: "skipped_insufficient_funds", OccurredAt: time.Now()}, {Key: "wallet:aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", Kind: "wallet_receipt", Status: "succeeded", Amount: 101, OccurredAt: time.Now(), Reference: "sim-alloc-aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}} {
		if _, e := ContentFor(tc); e != nil {
			t.Fatal(e)
		}
	}
	if Money(101) != "NGN 1.01" || Money(9999999999999999) != "NGN 99,999,999,999,999.99" {
		t.Fatal("money format")
	}
}
func TestSMTPGuard(t *testing.T) {
	s := SMTP{Host: "smtp-relay.brevo.com", Port: "587", From: "sender@example.com", Login: "x", Password: "y"}
	if !s.Valid() {
		t.Fatal("valid configuration rejected")
	}
	s.Host = "other.example"
	if s.Valid() {
		t.Fatal("unapproved host accepted")
	}
	s.Host = "smtp-relay.brevo.com"
	s.Port = "25"
	if s.Valid() {
		t.Fatal("plaintext port accepted")
	}
}
