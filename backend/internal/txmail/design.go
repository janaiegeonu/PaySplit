package txmail

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strings"
	"time"
)

//go:embed paysplit-mark.png
var brandPNG []byte

//go:embed email.html
var emailHTML string
var design = template.Must(template.New("email").Parse(emailHTML))

type step struct{ Number, Title, Description string }
type designData struct {
	Content
	Eyebrow, Headline, Intro, Badge, Section, Note, Next, AmountLabel string
	Welcome, Financial, Monthly, Alert                                bool
	Steps                                                             []step
}

func layout(e Event) (designData, error) {
	c, err := ContentFor(e)
	if err != nil {
		return designData{}, err
	}
	d := designData{Content: c, Headline: c.Title, Intro: c.Body, Eyebrow: "ACCOUNT ACTIVITY", Badge: "RECORDED", Section: "Transaction details", Next: "Sign in using your usual trusted PaySplit address to review the complete record.", Note: "This is an assessment sandbox notification. No real funds were moved."}
	switch e.Kind {
	case "welcome":
		d.Welcome = true
		d.Eyebrow = "WELCOME TO YOUR WORKSPACE"
		d.Headline = "Make every payday count."
		d.Intro = "Welcome to PaySplit. Your email is verified, and your account is ready for the next step. Build a plan for your salary before payday, organise your money by purpose and follow every allocation in one place."
		d.Badge = "EMAIL VERIFIED"
		d.Section = "Your first steps"
		d.Next = "Open PaySplit using your usual trusted address and complete your profile to get started."
		d.Note = "You are exploring the assessment sandbox. Identity verification is required before eligible simulated financial activity; real-money transactions are not enabled."
		d.Steps = []step{{"01", "Complete your profile", "Add the required profile information and follow the identity verification steps."}, {"02", "Set up your destinations", "Create Wallets for savings and bills, or add eligible Beneficiaries."}, {"03", "Plan your payday", "Create fixed or percentage split rules and choose their priority. Review the plan before activation."}, {"04", "Track every movement", "Review your salary account, split history, transactions, receipts and statements."}}
	case "salary_received":
		d.Financial = true
		d.Eyebrow = "SALARY ACTIVITY"
		d.Badge = "CONFIRMED"
		d.AmountLabel = "Salary received"
		d.Section = "Receipt details"
		d.Next = "Review your salary balance and allocation history in PaySplit. A salary receipt does not mean every split has completed."
	case "wallet_receipt":
		d.Financial = true
		d.Eyebrow = "TRANSACTION RECEIPT"
		d.Badge = "POSTED"
		d.AmountLabel = "Amount allocated"
		d.Section = "Allocation details"
		d.Next = "Open Transactions in PaySplit to view the full receipt and available downloads."
	case "beneficiary_receipt":
		d.Financial = true
		d.Eyebrow = "TRANSFER RECEIPT"
		d.Badge = "SANDBOX CONFIRMED"
		d.AmountLabel = "Amount transferred"
		d.Section = "Transfer details"
		d.Next = "Open Transactions for the posted receipt, including the provider fee."
	case "allocation_alert":
		d.Alert = true
		d.Eyebrow = "ALLOCATION ALERT"
		d.Badge = "UNSUCCESSFUL"
		if e.Status == "skipped_insufficient_funds" {
			d.Badge = "SKIPPED"
		}
		d.Section = "Recorded outcome"
		d.Next = "Open your split history to review the outcome and any next steps. Do not treat this message as a request to retry a transfer."
	case "verification_result":
		d.Eyebrow = "IDENTITY VERIFICATION"
		d.Section = "Verification record"
		d.Note = "This verification notice relates to the assessment sandbox. It does not establish real-money eligibility."
		switch e.Status {
		case "approved":
			d.Badge = "SANDBOX APPROVED"
			d.Headline = "Your verification has been reviewed."
		case "action_required":
			d.Alert = true
			d.Badge = "ACTION REQUIRED"
			d.Headline = "Your verification needs attention."
		case "rejected":
			d.Alert = true
			d.Badge = "UNSUCCESSFUL"
			d.Headline = "An update on your verification."
		}
		d.Next = "Sign in and open your verification status to see the current decision and any available next steps."
	case "monthly_summary":
		d.Monthly = true
		d.Eyebrow = "MONTHLY REVIEW"
		d.Headline = "Your payday, in perspective."
		d.Badge = "PERIOD CLOSED"
		d.Section = "Your month in numbers"
		d.Next = "Open Split History or Transactions to explore the underlying records and generate an account statement."
	}
	return d, nil
}

func RenderHTML(e Event) ([]byte, error) {
	d, err := layout(e)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = design.Execute(&b, d)
	return b.Bytes(), err
}

func plain(d designData) string {
	var b strings.Builder
	fmt.Fprintf(&b, "PaySplit | %s\r\n%s\r\n%s\r\n\r\n%s\r\n", d.Eyebrow, d.Headline, d.Badge, d.Intro)
	if d.Monthly {
		fmt.Fprintf(&b, "\r\nPeriod: %s\r\nSalary received: %s\r\nInternal Wallet allocations: %s\r\nCompleted split evaluations: %s\r\nFailed or skipped allocations: %s\r\n", d.Period, d.SalaryTotal, d.Amount, d.ExecutionCount, d.AlertCount)
	} else if d.Amount != "" {
		fmt.Fprintf(&b, "\r\n%s: %s\r\n", d.AmountLabel, d.Amount)
	}
	if d.Reference != "" && !d.Monthly {
		fmt.Fprintf(&b, "Reference: %s\r\n", d.Reference)
	}
	for _, s := range d.Steps {
		fmt.Fprintf(&b, "\r\n%s. %s\r\n%s\r\n", s.Number, s.Title, s.Description)
	}
	fmt.Fprintf(&b, "\r\nRecorded: %s\r\n\r\n%s\r\n\r\n%s\r\nNever share your password, PIN or verification codes.\r\n", d.Date, d.Next, d.Note)
	return b.String()
}
func qpPart(w *multipart.Writer, contentType string, data []byte) error {
	h := make(textproto.MIMEHeader)
	h.Set("Content-Type", contentType)
	h.Set("Content-Transfer-Encoding", "quoted-printable")
	p, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	q := quotedprintable.NewWriter(p)
	if _, err = q.Write(data); err != nil {
		return err
	}
	return q.Close()
}
func Message(from, to string, e Event) ([]byte, error) {
	if _, err := Mailbox(from); err != nil {
		return nil, err
	}
	if _, err := Mailbox(to); err != nil {
		return nil, err
	}
	d, err := layout(e)
	if err != nil {
		return nil, err
	}
	var html bytes.Buffer
	if err = design.Execute(&html, d); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	alt := multipart.NewWriter(&b)
	fmt.Fprintf(&b, "From: PaySplit <%s>\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%q\r\n\r\n", from, to, mime.QEncoding.Encode("UTF-8", "[Sandbox] PaySplit - "+d.Title), time.Now().Format(time.RFC1123Z), alt.Boundary())
	if err = qpPart(alt, "text/plain; charset=UTF-8", []byte(plain(d))); err != nil {
		return nil, err
	}
	var relatedBody bytes.Buffer
	related := multipart.NewWriter(&relatedBody)
	if err = qpPart(related, "text/html; charset=UTF-8", html.Bytes()); err != nil {
		return nil, err
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Type", "image/png")
	h.Set("Content-Transfer-Encoding", "base64")
	h.Set("Content-ID", "<paysplit-brand-mark>")
	h.Set("Content-Disposition", "inline; filename=paysplit-mark.png")
	part, err := related.CreatePart(h)
	if err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(brandPNG)
	for len(encoded) > 76 {
		if _, err = io.WriteString(part, encoded[:76]+"\r\n"); err != nil {
			return nil, err
		}
		encoded = encoded[76:]
	}
	if _, err = io.WriteString(part, encoded+"\r\n"); err != nil {
		return nil, err
	}
	if err = related.Close(); err != nil {
		return nil, err
	}
	h = make(textproto.MIMEHeader)
	h.Set("Content-Type", fmt.Sprintf("multipart/related; type=%q; boundary=%q", "text/html", related.Boundary()))
	part, err = alt.CreatePart(h)
	if err != nil {
		return nil, err
	}
	if _, err = part.Write(relatedBody.Bytes()); err != nil {
		return nil, err
	}
	if err = alt.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
