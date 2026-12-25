package transactions

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"math/big"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var ErrNotFound = errors.New("transaction not found")
var ErrTooLarge = errors.New("statement exceeds export limit")
var ErrInvalid = errors.New("invalid query")
var idPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const maxRows = 5000
const maxSafe int64 = 9007199254740991

var types = map[string]bool{"salary_credit": true, "admin_test_payin": true, "wallet_allocation": true, "beneficiary_transfer": true, "beneficiary_reservation": true, "wallet_to_salary": true, "fee": true, "refund": true, "reversal": true}
var statuses = map[string]bool{"pending": true, "processing": true, "succeeded": true, "failed": true, "reversed": true, "requires_reconciliation": true}

type Record struct {
	ID                string     `json:"id"`
	Reference         string     `json:"reference"`
	Type              string     `json:"transactionType"`
	Status            string     `json:"status"`
	Amount            int64      `json:"amountKobo"`
	Fee               int64      `json:"feeKobo"`
	Currency          string     `json:"currency"`
	Description       *string    `json:"description"`
	Source            *string    `json:"source"`
	Destination       *string    `json:"destination"`
	Provider          *string    `json:"provider"`
	Environment       *string    `json:"providerEnvironment"`
	ProviderReference *string    `json:"providerReference"`
	SalaryPaymentID   *string    `json:"salaryPaymentId"`
	ExecutionID       *string    `json:"splitExecutionId"`
	RuleID            *string    `json:"splitRuleId"`
	DestinationType   *string    `json:"destinationType"`
	DestinationID     *string    `json:"destinationId"`
	DestinationName   *string    `json:"destinationName"`
	RuleName          *string    `json:"ruleName"`
	FailureReason     *string    `json:"failureReason"`
	ReversalID        *string    `json:"reversalOfTransactionId"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	CompletedAt       *time.Time `json:"completedAt"`
	JournalID         *string    `json:"journalId"`
	JournalType       *string    `json:"journalType"`
	JournalStatus     *string    `json:"journalStatus"`
	PostedAt          *time.Time `json:"postedAt"`
	Simulated         bool       `json:"simulated"`
	ReceiptAvailable  bool       `json:"receiptAvailable"`
}

func (r *Record) prepare() error {
	if r.Amount <= 0 || r.Amount > maxSafe || r.Fee < 0 || r.Fee > maxSafe {
		return ErrInvalid
	}
	r.Simulated = r.Provider != nil && (*r.Provider == "local_sandbox" || *r.Provider == "flutterwave") && r.Environment != nil && *r.Environment == "sandbox"
	// Limit receipts to the two supported, actually posted synthetic movements.
	r.ReceiptAvailable = r.Simulated && r.Currency == "NGN" && r.Status == "succeeded" && r.CompletedAt != nil && r.JournalID != nil && r.JournalStatus != nil && *r.JournalStatus == "posted" && r.PostedAt != nil && (r.Type == "admin_test_payin" || (r.Type == "salary_credit" && r.Provider != nil && *r.Provider == "flutterwave") || r.Type == "wallet_allocation" || (r.Type == "beneficiary_transfer" && r.Provider != nil && *r.Provider == "flutterwave" && r.ProviderReference != nil && r.JournalType != nil && *r.JournalType == "beneficiary_settlement"))
	return nil
}

type Filter struct {
	Type, Status, Search, Wallet, Beneficiary string
	From, Until                               *time.Time
	Limit, Offset                             int
}

func parseDate(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", s, time.FixedZone("WAT", 3600))
}
func parseFilter(q url.Values, statement bool) (Filter, error) {
	f := Filter{Limit: 20}
	for k, v := range q {
		if len(v) != 1 || v[0] == "" {
			return f, ErrInvalid
		}
		s := v[0]
		if statement && k != "from" && k != "to" {
			return f, ErrInvalid
		}
		switch k {
		case "type":
			if !types[s] {
				return f, ErrInvalid
			}
			f.Type = s
		case "status":
			if !statuses[s] {
				return f, ErrInvalid
			}
			f.Status = s
		case "q":
			s = strings.TrimSpace(s)
			if len(s) == 0 || len(s) > 200 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
				return f, ErrInvalid
			}
			f.Search = s
		case "walletId":
			if !idPattern.MatchString(s) {
				return f, ErrInvalid
			}
			f.Wallet = strings.ToLower(s)
		case "beneficiaryId":
			if !idPattern.MatchString(s) {
				return f, ErrInvalid
			}
			f.Beneficiary = strings.ToLower(s)
		case "from", "to":
			d, e := parseDate(s)
			if e != nil {
				return f, ErrInvalid
			}
			if k == "from" {
				f.From = &d
			} else {
				d = d.AddDate(0, 0, 1)
				f.Until = &d
			}
		case "limit", "offset":
			n, e := strconv.Atoi(s)
			if e != nil {
				return f, ErrInvalid
			}
			if k == "limit" {
				f.Limit = n
			} else {
				f.Offset = n
			}
		default:
			return f, ErrInvalid
		}
	}
	if f.Limit < 1 || f.Limit > 100 || f.Offset < 0 || f.Offset > 1000000 || (f.Wallet != "" && f.Beneficiary != "") {
		return f, ErrInvalid
	}
	if f.From != nil && f.Until != nil && !f.From.Before(*f.Until) {
		return f, ErrInvalid
	}
	if statement && (f.From == nil || f.Until == nil || f.Until.Sub(*f.From) > 366*24*time.Hour) {
		return f, ErrInvalid
	}
	return f, nil
}

type Movement struct {
	Reference, Type string
	PostedAt        time.Time
	Debit, Credit   int64
}
type Statement struct {
	Opening string
	Rows    []Movement
}
type Store interface {
	List(context.Context, string, Filter) ([]Record, error)
	Get(context.Context, string, string) (Record, error)
	Statement(context.Context, string, Filter) (Statement, error)
}

func safeCell(s string) string {
	t := strings.TrimLeftFunc(s, unicode.IsSpace)
	if strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") || strings.HasPrefix(s, "\n") || (len(t) > 0 && strings.ContainsRune("=+-@", rune(t[0]))) {
		return "'" + s
	}
	return s
}
func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
func writeReceipt(w io.Writer, r Record) error {
	c := csv.NewWriter(w)
	for _, row := range [][]string{{"PaySplit synthetic receipt - no real funds", ""}, {"Reference", safeCell(r.Reference)}, {"Type", r.Type}, {"Status", r.Status}, {"Amount kobo", strconv.FormatInt(r.Amount, 10)}, {"Fee kobo", strconv.FormatInt(r.Fee, 10)}, {"Currency", r.Currency}, {"Posted at UTC", r.PostedAt.UTC().Format(time.RFC3339Nano)}, {"Source", safeCell(str(r.Source))}, {"Destination", safeCell(str(r.Destination))}, {"Provider reference", safeCell(str(r.ProviderReference))}, {"Environment", "sandbox"}} {
		if e := c.Write(row); e != nil {
			return e
		}
	}
	c.Flush()
	return c.Error()
}
func writeStatement(w io.Writer, s Statement, f Filter) error {
	opening, ok := new(big.Int).SetString(s.Opening, 10)
	if !ok || len(s.Rows) > maxRows || f.From == nil || f.Until == nil {
		return ErrInvalid
	}
	balance := new(big.Int).Set(opening)
	debits, credits := new(big.Int), new(big.Int)
	c := csv.NewWriter(w)
	write := func(row ...string) error {
		for len(row) < 6 {
			row = append(row, "")
		}
		return c.Write(row)
	}
	for _, row := range [][]string{{"PaySplit sandbox statement - no real funds"}, {"Scope", "Combined salary and wallet liabilities; posted sandbox journals only"}, {"Currency", "NGN (all amounts in kobo)"}, {"Period WAT", f.From.Format("2006-01-02"), f.Until.AddDate(0, 0, -1).Format("2006-01-02")}, {"Opening balance kobo", opening.String()}, {"Posted at UTC", "Reference", "Type", "Debit kobo", "Credit kobo", "Combined balance kobo"}} {
		if e := write(row...); e != nil {
			return e
		}
	}
	for _, r := range s.Rows {
		if r.Debit < 0 || r.Credit < 0 {
			return ErrInvalid
		}
		d, cr := big.NewInt(r.Debit), big.NewInt(r.Credit)
		debits.Add(debits, d)
		credits.Add(credits, cr)
		balance.Sub(balance, d)
		balance.Add(balance, cr)
		if e := write(r.PostedAt.UTC().Format(time.RFC3339Nano), safeCell(r.Reference), r.Type, d.String(), cr.String(), balance.String()); e != nil {
			return e
		}
	}
	if e := write("Total debits kobo", debits.String()); e != nil {
		return e
	}
	if e := write("Total credits kobo", credits.String()); e != nil {
		return e
	}
	if e := write("Closing balance kobo", balance.String()); e != nil {
		return e
	}
	c.Flush()
	return c.Error()
}
