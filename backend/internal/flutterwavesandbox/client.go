// Package flutterwavesandbox verifies V3 test-mode payment evidence. It never posts ledger entries.
package flutterwavesandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const baseURL = "https://api.flutterwave.com/v3"

var decimal = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,2})?$`)
var account = regexp.MustCompile(`^[0-9]{10}$`)
var reference = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,160}$`)

// Kobo accepts only nonnegative, exactly representable NGN amounts.
func Kobo(n json.Number) (int64, error) {
	s := string(n)
	if !decimal.MatchString(s) {
		return 0, errors.New("invalid NGN amount")
	}
	p := strings.Split(s, ".")
	whole, e := strconv.ParseInt(p[0], 10, 64)
	if e != nil {
		return 0, e
	}
	var cents int64
	if len(p) == 2 {
		f := p[1]
		if len(f) == 1 {
			f += "0"
		}
		cents, _ = strconv.ParseInt(f, 10, 64)
	}
	return whole*100 + cents, nil
}

type Client struct {
	key, base string
	http      *http.Client
}

func New(key string) (*Client, error) {
	if !strings.HasPrefix(key, "FLWSECK_TEST-") || len(key) <= len("FLWSECK_TEST-") || strings.ContainsAny(key, "\r\n\t ") {
		return nil, errors.New("Flutterwave V3 test secret required")
	}
	return &Client{key: key, base: baseURL, http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) get(ctx context.Context, path string, out any) error {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	r, e := c.http.Do(req)
	if e != nil {
		return errors.New("provider request unavailable")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("provider returned HTTP %d", r.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if e != nil || len(b) > 1<<20 {
		return errors.New("provider response invalid or too large")
	}
	var envelope struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if json.Unmarshal(b, &envelope) != nil || envelope.Status != "success" || len(envelope.Data) == 0 {
		return errors.New("provider did not confirm retrieval")
	}
	if json.Unmarshal(envelope.Data, out) != nil {
		return errors.New("invalid provider data")
	}
	return nil
}

type Charge struct {
	ID          int64       `json:"id"`
	Ref         string      `json:"tx_ref"`
	ProviderRef string      `json:"flw_ref"`
	Status      string      `json:"status"`
	Currency    string      `json:"currency"`
	Method      string      `json:"payment_type"`
	Amount      json.Number `json:"amount"`
	Charged     json.Number `json:"charged_amount"`
	Fee         json.Number `json:"app_fee"`
	MerchantFee json.Number `json:"merchant_fee"`
	Settled     json.Number `json:"amount_settled"`
	Meta        struct {
		Account string `json:"virtualaccountnumber"`
	} `json:"meta"`
}
type Transfer struct {
	ID            int64       `json:"id"`
	Ref           string      `json:"reference"`
	Status        string      `json:"status"`
	Currency      string      `json:"currency"`
	DebitCurrency string      `json:"debit_currency"`
	Bank          string      `json:"bank_code"`
	Account       string      `json:"account_number"`
	Amount        json.Number `json:"amount"`
	Fee           json.Number `json:"fee"`
}
type Evidence struct {
	Kind            string `json:"kind"`
	ID              int64  `json:"id"`
	Reference       string `json:"reference"`
	Status          string `json:"status"`
	Currency        string `json:"currency"`
	AccountLast4    string `json:"accountLast4,omitempty"`
	AmountKobo      int64  `json:"amountKobo"`
	FeeKobo         int64  `json:"feeKobo"`
	MerchantFeeKobo int64  `json:"merchantFeeKobo,omitempty"`
	SettledKobo     *int64 `json:"settledKobo,omitempty"`
	ExpectedMatched bool   `json:"expectedMatched"`
	Environment     string `json:"environment"`
	LedgerPosted    bool   `json:"ledgerPosted"`
}

func last4(s string) string {
	if len(s) == 10 && account.MatchString(s) {
		return s[6:]
	}
	return ""
}
func (c *Client) Charge(ctx context.Context, id int64) (Charge, error) {
	var p Charge
	if id <= 0 {
		return p, errors.New("invalid provider ID")
	}
	e := c.get(ctx, fmt.Sprintf("/transactions/%d/verify", id), &p)
	if e == nil && p.ID != id {
		e = errors.New("provider ID mismatch")
	}
	return p, e
}
func (c *Client) Transfer(ctx context.Context, id int64) (Transfer, error) {
	var p Transfer
	if id <= 0 {
		return p, errors.New("invalid provider ID")
	}
	e := c.get(ctx, fmt.Sprintf("/transfers/%d", id), &p)
	if e == nil && p.ID != id {
		e = errors.New("provider ID mismatch")
	}
	return p, e
}
func (p Charge) Evidence() (Evidence, error) {
	return p.evidence(true)
}

func (p Charge) evidence(requireAccount bool) (Evidence, error) {
	a, e := Kobo(p.Amount)
	if e != nil {
		return Evidence{}, e
	}
	ch, e := Kobo(p.Charged)
	if e != nil {
		return Evidence{}, e
	}
	f, e := Kobo(p.Fee)
	if e != nil {
		return Evidence{}, e
	}
	mf, e := Kobo(p.MerchantFee)
	if e != nil {
		return Evidence{}, e
	}
	s, e := Kobo(p.Settled)
	if e != nil {
		return Evidence{}, e
	}
	if p.ID <= 0 || !reference.MatchString(p.Ref) || p.Currency != "NGN" || p.Method != "bank_transfer" || p.Status != "successful" || (requireAccount && !account.MatchString(p.Meta.Account)) || a <= 0 || ch != a || s <= 0 || s > a || f+mf != a-s {
		return Evidence{}, errors.New("charge is not a matching, successful NGN bank receipt with reconciled fees")
	}
	return Evidence{Kind: "charge", ID: p.ID, Reference: p.Ref, Status: "successful", Currency: p.Currency, AccountLast4: last4(p.Meta.Account), AmountKobo: a, FeeKobo: f, MerchantFeeKobo: mf, SettledKobo: &s, Environment: "test"}, nil
}
func (p Charge) Match(ref, acct string, amount int64) (Evidence, error) {
	e, err := p.Evidence()
	if err != nil {
		return e, err
	}
	if ref != p.Ref || acct != p.Meta.Account || amount != e.AmountKobo {
		return Evidence{}, errors.New("charge reference, receiving account or amount mismatch")
	}
	e.ExpectedMatched = true
	return e, nil
}

// MatchRecordedAccount is only for an already recorded sandbox charge whose
// ID was returned by the provider at initiation. The caller retrieves the
// original virtual account independently with the same test API credential.
// A conflicting receiving-account field is never ignored.
func (p Charge) MatchRecordedAccount(ref, acct, orderRef, flwRef string, amount int64, verified VirtualAccount) (Evidence, error) {
	if !verified.Valid() || !account.MatchString(acct) || verified.AccountNumber != acct || verified.OrderRef != orderRef || verified.FlwRef != flwRef || p.Ref != ref || !reference.MatchString(ref) || (p.Meta.Account != "" && p.Meta.Account != acct) {
		return Evidence{}, errors.New("recorded virtual account binding mismatch")
	}
	e, err := p.evidence(false)
	if err != nil {
		return Evidence{}, err
	}
	if e.AmountKobo != amount {
		return Evidence{}, errors.New("recorded charge amount mismatch")
	}
	e.AccountLast4 = last4(acct)
	e.ExpectedMatched = true
	return e, nil
}

func (p Transfer) Evidence() (Evidence, error) {
	a, e := Kobo(p.Amount)
	if e != nil {
		return Evidence{}, e
	}
	f, e := Kobo(p.Fee)
	if e != nil {
		return Evidence{}, e
	}
	status := strings.ToUpper(p.Status)
	switch status {
	case "NEW", "PENDING", "SUCCESSFUL", "FAILED":
	default:
		return Evidence{}, errors.New("unrecognized payout status")
	}
	if p.ID <= 0 || !reference.MatchString(p.Ref) || p.Currency != "NGN" || p.DebitCurrency != "NGN" || a <= 0 || p.Bank == "" {
		return Evidence{}, errors.New("invalid NGN transfer")
	}
	return Evidence{Kind: "transfer", ID: p.ID, Reference: p.Ref, Status: status, Currency: p.Currency, AccountLast4: last4(p.Account), AmountKobo: a, FeeKobo: f, Environment: "test"}, nil
}
func (p Transfer) Match(ref, bank, acct string, amount int64) (Evidence, error) {
	e, err := p.Evidence()
	if err != nil {
		return e, err
	}
	if ref != p.Ref || bank != p.Bank || !account.MatchString(acct) || acct != p.Account || amount != e.AmountKobo {
		return Evidence{}, errors.New("transfer reference, bank, account or amount mismatch (masked account cannot be matched)")
	}
	e.ExpectedMatched = true
	return e, nil
}
