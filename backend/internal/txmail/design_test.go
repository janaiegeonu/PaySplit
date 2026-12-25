package txmail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestProfessionalEmailMIME(t *testing.T) {
	e := Event{Key: "welcome:aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", Kind: "welcome", Status: "verified", OccurredAt: time.Now()}
	raw, err := Message("sender@example.com", "tester@example.com", e)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	typ, p, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || typ != "multipart/alternative" {
		t.Fatal(typ, err)
	}
	a := multipart.NewReader(m.Body, p["boundary"])
	text, err := a.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(text)
	if err != nil || !strings.Contains(string(b), "Complete your profile") {
		t.Fatal("missing text fallback", err)
	}
	rel, err := a.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	typ, p, err = mime.ParseMediaType(rel.Header.Get("Content-Type"))
	if err != nil || typ != "multipart/related" {
		t.Fatal(typ, err)
	}
	r := multipart.NewReader(rel, p["boundary"])
	html, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	b, err = io.ReadAll(html)
	if err != nil || !strings.Contains(string(b), "cid:paysplit-brand-mark") || !strings.Contains(string(b), "Make every payday count.") || !strings.Contains(string(b), "NO REAL FUNDS") {
		t.Fatal("missing HTML content", err)
	}
	img, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if img.Header.Get("Content-ID") != "<paysplit-brand-mark>" {
		t.Fatal("wrong inline image")
	}
	b, err = io.ReadAll(base64.NewDecoder(base64.StdEncoding, img))
	if err != nil || !bytes.Equal(b, brandPNG) {
		t.Fatal("logo attachment mismatch", err)
	}
	if _, err = r.NextPart(); err != io.EOF {
		t.Fatal("unexpected related part", err)
	}
	if _, err = a.NextPart(); err != io.EOF {
		t.Fatal("unexpected alternative part", err)
	}
}
func TestAllEmailLayouts(t *testing.T) {
	id := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	now := time.Now()
	wat := time.FixedZone("WAT", 3600)
	cases := []struct {
		e    Event
		want string
	}{
		{Event{Key: "salary:" + id, Kind: "salary_received", Status: "confirmed", Amount: 30000000, OccurredAt: now}, "NGN 300,000.00"},
		{Event{Key: "wallet:" + id, Kind: "wallet_receipt", Status: "succeeded", Amount: 10000000, Reference: "sim-alloc-" + id, OccurredAt: now}, "not an external bank transfer"},
		{Event{Key: "allocation:" + id, Kind: "allocation_alert", Status: "skipped_insufficient_funds", OccurredAt: now}, "SKIPPED"},
		{Event{Key: "kyc:" + id + ":approved", Kind: "verification_result", Status: "approved", OccurredAt: now}, "SANDBOX APPROVED"},
		{Event{Key: "kyc:" + id + ":action_required", Kind: "verification_result", Status: "action_required", OccurredAt: now}, "ACTION REQUIRED"},
		{Event{Key: "kyc:" + id + ":rejected", Kind: "verification_result", Status: "rejected", OccurredAt: now}, "UNSUCCESSFUL"},
		{Event{Key: "monthly:2025-11", Kind: "monthly_summary", Status: "closed", Reference: "2025-11", OccurredAt: time.Date(2025, 12, 1, 0, 0, 0, 0, wat), SalaryTotal: 30000000, Amount: 10000000, ExecutionCount: 1}, "November 2025"},
	}
	for _, c := range cases {
		b, err := RenderHTML(c.e)
		if err != nil || !strings.Contains(string(b), c.want) || !strings.Contains(string(b), "NO REAL FUNDS") {
			t.Fatal(c.e.Kind, err)
		}
		if strings.Contains(string(b), "ZgotmplZ") {
			t.Fatal("unsafe template output")
		}
	}
}
