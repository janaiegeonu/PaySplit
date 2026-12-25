package txmail

import (
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

type Event struct {
	Key, Kind, Status                       string
	Amount                                  int64
	SalaryTotal, ExecutionCount, AlertCount int64
	OccurredAt                              time.Time
	Reference                               string
}

var keyPattern = regexp.MustCompile(`^(salary|allocation|wallet|beneficiary|welcome):[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var kycKeyPattern = regexp.MustCompile(`^kyc:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}:(approved|action_required|rejected)$`)
var referencePattern = regexp.MustCompile(`^(sim|flw)-alloc-[0-9a-f-]{36}$`)

func Mailbox(s string) (string, error) {
	if len(s) > 254 || strings.ContainsAny(s, "\r\n\t ") {
		return "", errors.New("invalid mailbox")
	}
	for _, r := range s {
		if r < 33 || r > 126 {
			return "", errors.New("invalid mailbox")
		}
	}
	a, e := mail.ParseAddress(s)
	if e != nil || a.Name != "" || a.Address != s {
		return "", errors.New("invalid mailbox")
	}
	return a.Address, nil
}
func Money(k int64) string {
	if k < 0 {
		return "Unavailable"
	}
	s := fmt.Sprintf("%d", k/100)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return fmt.Sprintf("NGN %s.%02d", s, k%100)
}

type Content struct{ Title, Body, Amount, Reference, Date, Period, SalaryTotal, ExecutionCount, AlertCount string }

func ContentFor(e Event) (Content, error) {
	if e.OccurredAt.IsZero() || e.Amount < 0 || e.SalaryTotal < 0 || e.ExecutionCount < 0 || e.AlertCount < 0 ||
		(!keyPattern.MatchString(e.Key) && !kycKeyPattern.MatchString(e.Key) && !strings.HasPrefix(e.Key, "monthly:")) ||
		(e.Kind != "monthly_summary" && (e.SalaryTotal != 0 || e.ExecutionCount != 0 || e.AlertCount != 0)) {
		return Content{}, errors.New("invalid event")
	}
	c := Content{Date: e.OccurredAt.In(time.FixedZone("WAT", 3600)).Format("02 Jan 2006, 15:04 WAT")}
	switch {
	case e.Kind == "salary_received" && strings.HasPrefix(e.Key, "salary:") && e.Status == "confirmed" && e.Amount > 0:
		c.Title = "Salary received"
		c.Body = "A synthetic salary receipt was posted to your PaySplit salary balance."
		c.Amount = Money(e.Amount)
	case e.Kind == "wallet_receipt" && strings.HasPrefix(e.Key, "wallet:") && e.Status == "succeeded" && e.Amount > 0 && referencePattern.MatchString(e.Reference):
		c.Title = "Wallet allocation receipt"
		c.Body = "A synthetic internal Wallet allocation was posted successfully. This is not an external bank transfer."
		c.Amount = Money(e.Amount)
		c.Reference = e.Reference
	case e.Kind == "beneficiary_receipt" && strings.HasPrefix(e.Key, "beneficiary:") && e.Status == "succeeded" && e.Amount > 0 && e.Reference == "flw-payout-"+strings.TrimPrefix(e.Key, "beneficiary:"):
		c.Title = "Beneficiary transfer receipt"
		c.Body = "A Flutterwave sandbox beneficiary transfer was independently confirmed and settled. No real funds moved."
		c.Amount = Money(e.Amount)
		c.Reference = e.Reference
	case e.Kind == "allocation_alert" && strings.HasPrefix(e.Key, "allocation:") && (e.Status == "failed" || e.Status == "skipped_insufficient_funds"):
		c.Title = "Allocation update"
		c.Body = "An allocation was unsuccessful. Open PaySplit to review the recorded outcome."
		if e.Status == "skipped_insufficient_funds" {
			c.Body = "An allocation was skipped due to insufficient funds. Open PaySplit to review the recorded outcome."
		}
	case e.Kind == "welcome" && keyPattern.MatchString(e.Key) && strings.HasPrefix(e.Key, "welcome:") && e.Status == "verified" && e.Amount == 0 && e.Reference == "":
		c.Title = "Welcome to PaySplit"
		c.Body = "Your email address has been verified. Sign in to complete your profile and explore salary planning in the assessment sandbox."
	case e.Kind == "verification_result" && kycKeyPattern.MatchString(e.Key) && strings.HasSuffix(e.Key, ":"+e.Status) && e.Amount == 0 && e.Reference == "":
		c.Title = "Verification status update"
		switch e.Status {
		case "approved":
			c.Body = "Your identity verification was recorded as approved for the assessment sandbox. This is not approval for real-money transactions. Sign in to see your current eligibility."
		case "action_required":
			c.Body = "Your verification requires further action. Sign in to see the next steps."
		case "rejected":
			c.Body = "Your verification was recorded as unsuccessful. Sign in to review your current status and next steps."
		}
	case e.Kind == "monthly_summary" && e.Status == "closed" && e.Key == "monthly:"+e.Reference:
		wat := time.FixedZone("WAT", 3600)
		month, err := time.ParseInLocation("2006-01", e.Reference, wat)
		if err != nil || month.Format("2006-01") != e.Reference || !e.OccurredAt.Equal(month.AddDate(0, 1, 0)) || e.OccurredAt.After(time.Now()) {
			return Content{}, errors.New("invalid closed month")
		}
		c.Title = "Your monthly split summary"
		c.Body = "Here is your recorded sandbox activity for the completed month. Internal Wallet allocations are not additional salary income. These totals are not a current balance or external disbursement receipt."
		c.Period = month.Format("January 2006")
		c.SalaryTotal = Money(e.SalaryTotal)
		c.Amount = Money(e.Amount)
		c.ExecutionCount = fmt.Sprint(e.ExecutionCount)
		c.AlertCount = fmt.Sprint(e.AlertCount)
	default:
		return Content{}, errors.New("unsupported event evidence")
	}
	return c, nil
}
