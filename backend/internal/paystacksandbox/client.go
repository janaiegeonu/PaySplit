// Package paystacksandbox provides operator-only test-provider evidence checks.
// It never posts ledger records, issues payouts or provisions live accounts.
package paystacksandbox

import (
	"bytes"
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

var customerPattern = regexp.MustCompile(`^CUS_[A-Za-z0-9]{1,80}$`)
var referencePattern = regexp.MustCompile(`^[A-Za-z0-9._=-]{1,100}$`)
var accountPattern = regexp.MustCompile(`^[0-9]{10}$`)

const maxBody = 1 << 20

type Client struct {
	key  string
	http *http.Client
}

func New(key string) (*Client, error) {
	if !strings.HasPrefix(key, "sk_test_") || len(key) <= 16 || strings.TrimSpace(key) != key || strings.ContainsAny(key, "\r\n\t ") {
		return nil, errors.New("test secret key required; live keys prohibited")
	}
	return &Client{key: key, http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) call(ctx context.Context, method, path string, input any, out any) error {
	var body io.Reader
	if input != nil {
		b, e := json.Marshal(input)
		if e != nil {
			return errors.New("cannot encode request")
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, "https://api.paystack.co"+path, body)
	if e != nil {
		return errors.New("invalid request")
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, e := c.http.Do(req)
	if e != nil {
		return errors.New("provider network error; for creation inspect dashboard before retrying")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("provider HTTP %d; inspect test dashboard and permissions", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if e != nil || len(b) > maxBody {
		return errors.New("invalid provider response size")
	}
	var envelope struct {
		Status bool            `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if json.Unmarshal(b, &envelope) != nil || !envelope.Status || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return errors.New("provider did not confirm request")
	}
	if json.Unmarshal(envelope.Data, out) != nil {
		return errors.New("unexpected provider data format")
	}
	return nil
}

type Account struct {
	ID            uint64 `json:"id"`
	AccountName   string `json:"account_name"`
	AccountNumber string `json:"account_number"`
	Currency      string `json:"currency"`
	Active        bool   `json:"active"`
	Assigned      bool   `json:"assigned"`
	Bank          struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	} `json:"bank"`
	Customer struct {
		Code string `json:"customer_code"`
	} `json:"customer"`
}

func (a Account) valid(customer string) bool {
	return a.ID > 0 && a.Active && a.Assigned && a.Currency == "NGN" && a.Bank.Slug == "test-bank" && accountPattern.MatchString(a.AccountNumber) && a.AccountName != "" && a.Customer.Code == customer && customerPattern.MatchString(customer)
}
func (c *Client) CreateAccount(ctx context.Context, customer string, confirmed bool) (Account, error) {
	var a Account
	if !confirmed || !customerPattern.MatchString(customer) {
		return a, errors.New("explicit confirmation and existing test customer code required")
	}
	if e := c.call(ctx, http.MethodPost, "/dedicated_account", map[string]string{"customer": customer, "preferred_bank": "test-bank"}, &a); e != nil {
		return Account{}, e
	}
	if !a.valid(customer) {
		return Account{}, errors.New("account response not confirmed as assigned test-bank account; inspect provider dashboard before retrying")
	}
	return a, nil
}
func (c *Client) FetchAccount(ctx context.Context, id uint64, customer string) (Account, error) {
	var a Account
	if id == 0 || !customerPattern.MatchString(customer) {
		return a, errors.New("account ID and existing test customer code required")
	}
	if e := c.call(ctx, http.MethodGet, "/dedicated_account/"+strconv.FormatUint(id, 10), nil, &a); e != nil {
		return Account{}, e
	}
	if a.ID != id || !a.valid(customer) {
		return Account{}, errors.New("test account ownership or status mismatch")
	}
	return a, nil
}

type transaction struct {
	ID        uint64 `json:"id"`
	Domain    string `json:"domain"`
	Status    string `json:"status"`
	Reference string `json:"reference"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Channel   string `json:"channel"`
	PaidAt    string `json:"paid_at"`
	Customer  struct {
		Code string `json:"customer_code"`
	} `json:"customer"`
	Authorization struct {
		Channel      string `json:"channel"`
		Receiver     string `json:"receiver_bank_account_number"`
		ReceiverBank string `json:"receiver_bank"`
	} `json:"authorization"`
}
type Evidence struct {
	Provider              string `json:"provider"`
	Environment           string `json:"environment"`
	Reference             string `json:"reference"`
	ProviderTransactionID string `json:"providerTransactionId"`
	DedicatedAccountID    string `json:"dedicatedAccountId"`
	AmountKobo            int64  `json:"amountKobo"`
	Currency              string `json:"currency"`
	PaidAt                string `json:"paidAt"`
	ProviderVerified      bool   `json:"providerVerified"`
	LedgerPosted          bool   `json:"ledgerPosted"`
	SplitExecuted         bool   `json:"splitExecuted"`
}

func match(t transaction, a Account, ref string, amount int64) (Evidence, error) {
	if amount < 1 || amount > 1000000000 || !a.valid(a.Customer.Code) || !referencePattern.MatchString(ref) || t.ID == 0 || t.Domain != "test" || t.Status != "success" || t.Reference != ref || t.Amount != amount || t.Currency != "NGN" || (t.Channel != "dedicated_nuban" && t.Channel != "bank_transfer") || t.Authorization.Channel != "dedicated_nuban" || t.Customer.Code != a.Customer.Code || t.Authorization.Receiver != a.AccountNumber {
		return Evidence{}, errors.New("transaction not confirmed as matching expected test account, amount and reference")
	}
	paid, e := time.Parse(time.RFC3339, t.PaidAt)
	if e != nil || paid.After(time.Now().Add(time.Minute)) {
		return Evidence{}, errors.New("missing or invalid provider paid timestamp")
	}
	return Evidence{Provider: "paystack", Environment: "test", Reference: ref, ProviderTransactionID: strconv.FormatUint(t.ID, 10), DedicatedAccountID: strconv.FormatUint(a.ID, 10), AmountKobo: amount, Currency: "NGN", PaidAt: t.PaidAt, ProviderVerified: true}, nil
}
func (c *Client) Verify(ctx context.Context, id uint64, customer, ref string, amount int64) (Evidence, error) {
	if !referencePattern.MatchString(ref) || amount < 1 || amount > 1000000000 {
		return Evidence{}, errors.New("invalid reference or expected amount")
	}
	a, e := c.FetchAccount(ctx, id, customer)
	if e != nil {
		return Evidence{}, e
	}
	var t transaction
	if e = c.call(ctx, http.MethodGet, "/transaction/verify/"+ref, nil, &t); e != nil {
		return Evidence{}, e
	}
	return match(t, a, ref, amount)
}
