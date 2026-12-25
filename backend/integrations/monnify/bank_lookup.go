package monnify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Bank is a supported directory entry, not proof of payout eligibility.
type Bank struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// ResolvedBankAccount is transient sandbox evidence. The account number is
// deliberately excluded from JSON serialization. Never log this struct.
type ResolvedBankAccount struct {
	AccountNumber string `json:"-"`
	AccountName   string `json:"accountName"`
	BankCode      string `json:"bankCode"`
	BankName      string `json:"bankName"`
}

var lookupBankCode = regexp.MustCompile(`^[0-9]{3,12}$`)

func validLookupName(s string, max int) bool {
	if s == "" || strings.TrimSpace(s) != s || !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return false
		}
	}
	return true
}

// bankLookupGET uses the existing token cache and retries only a GET on 401.
func (c *Client) bankLookupGET(ctx context.Context, path string, out any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	err = c.do(ctx, http.MethodGet, path, token, nil, out)
	var api *APIError
	if errors.As(err, &api) && api.HTTPStatus == http.StatusUnauthorized {
		c.invalidateToken(token)
		token, err = c.accessToken(ctx)
		if err != nil {
			return err
		}
		return c.do(ctx, http.MethodGet, path, token, nil, out)
	}
	return err
}

// ListBanks retrieves the sandbox directory. Codes are strings so leading
// zeroes survive. Identical duplicates are collapsed; conflicting ones fail.
func (c *Client) ListBanks(ctx context.Context) ([]Bank, error) {
	var banks []Bank
	if err := c.bankLookupGET(ctx, "/api/v1/banks", &banks); err != nil {
		return nil, err
	}
	if len(banks) == 0 || len(banks) > 5000 {
		return nil, fmt.Errorf("%w: invalid bank directory size", ErrInvalidResponse)
	}
	seen := make(map[string]string, len(banks))
	result := make([]Bank, 0, len(banks))
	for _, b := range banks {
		b.Name = strings.TrimSpace(b.Name)
		if !lookupBankCode.MatchString(b.Code) || !validLookupName(b.Name, 120) {
			return nil, fmt.Errorf("%w: invalid bank directory entry", ErrInvalidResponse)
		}
		if old, ok := seen[b.Code]; ok {
			if old != b.Name {
				return nil, fmt.Errorf("%w: ambiguous bank code", ErrInvalidResponse)
			}
			continue
		}
		seen[b.Code] = b.Name
		result = append(result, b)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name == result[j].Name {
			return result[i].Code < result[j].Code
		}
		return result[i].Name < result[j].Name
	})
	return result, nil
}

// ResolveBankAccount performs a read-only name enquiry, not a transfer or KYC
// check. Only a matching account number and bank code are accepted. Use the
// provider directory's bank name; older responses may omit bankName.
func (c *Client) ResolveBankAccount(ctx context.Context, bankCode, accountNumber string) (*ResolvedBankAccount, error) {
	if !lookupBankCode.MatchString(bankCode) || !accountNumberPattern.MatchString(accountNumber) || accountNumber == "0000000000" {
		return nil, ErrInvalidInput
	}
	banks, err := c.ListBanks(ctx)
	if err != nil {
		return nil, err
	}
	bankName := ""
	for _, b := range banks {
		if b.Code == bankCode {
			bankName = b.Name
			break
		}
	}
	if bankName == "" {
		return nil, fmt.Errorf("%w: bank is not in provider directory", ErrInvalidInput)
	}
	q := url.Values{"accountNumber": {accountNumber}, "bankCode": {bankCode}}
	// Separate wire model because the public type deliberately masks the number.
	var wire struct {
		AccountNumber string `json:"accountNumber"`
		AccountName   string `json:"accountName"`
		BankCode      string `json:"bankCode"`
	}
	if err := c.bankLookupGET(ctx, "/api/v2/disbursements/account/validate?"+q.Encode(), &wire); err != nil {
		return nil, err
	}
	if wire.AccountNumber != accountNumber || wire.BankCode != bankCode {
		return nil, fmt.Errorf("%w: name enquiry account or bank mismatch", ErrInvalidResponse)
	}
	wire.AccountName = strings.TrimSpace(wire.AccountName)
	if !validLookupName(wire.AccountName, 160) {
		return nil, fmt.Errorf("%w: missing or invalid account name", ErrInvalidResponse)
	}
	return &ResolvedBankAccount{AccountNumber: accountNumber, AccountName: wire.AccountName, BankCode: bankCode, BankName: bankName}, nil
}
