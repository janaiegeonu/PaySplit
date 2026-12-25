package monnify

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
)

const reservedPath = "/api/v2/bank-transfer/reserved-accounts"
const sampleBVN = "21212121212"

var referencePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)
var bankCodePattern = regexp.MustCompile(`^[0-9]{3,6}$`)
var accountNumberPattern = regexp.MustCompile(`^[0-9]{10}$`)

// ReservedAccount contains only fields needed by the account service.
// Account numbers are sensitive: do not log or serialize this object to clients.
type ReservedAccount struct {
	ContractCode         string        `json:"contractCode"`
	AccountReference     string        `json:"accountReference"`
	ReservationReference string        `json:"reservationReference"`
	AccountName          string        `json:"accountName"`
	Currency             string        `json:"currencyCode"`
	Status               string        `json:"status"`
	Accounts             []BankAccount `json:"accounts"`
}
type BankAccount struct {
	BankCode      string `json:"bankCode"`
	BankName      string `json:"bankName"`
	AccountNumber string `json:"accountNumber"`
	AccountName   string `json:"accountName"`
}

// SandboxAccountInput is ONLY for isolated provider tests, never real users.
// A caller must persist its unique reference before invoking account creation.
type SandboxAccountInput struct{ Reference, PreferredBank string }

// CreateSandboxReservedAccount creates a synthetic account using Monnify's
// documented sample identity. It does NOT approve KYC or attach an account to a user.
// Do not retry on error: reconcile using GetReservedAccount with the same reference.
func (c *Client) CreateSandboxReservedAccount(ctx context.Context, in SandboxAccountInput) (*ReservedAccount, error) {
	if c == nil || !referencePattern.MatchString(in.Reference) || !strings.HasPrefix(in.Reference, "paysplit-probe-") || !bankCodePattern.MatchString(in.PreferredBank) {
		return nil, ErrInvalidInput
	}
	email := in.Reference + "@example.com"
	if _, err := mail.ParseAddress(email); err != nil {
		return nil, ErrInvalidInput
	}
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	payload := struct {
		Reference string   `json:"accountReference"`
		Name      string   `json:"accountName"`
		Currency  string   `json:"currencyCode"`
		Contract  string   `json:"contractCode"`
		Email     string   `json:"customerEmail"`
		Customer  string   `json:"customerName"`
		BVN       string   `json:"bvn"`
		AllBanks  bool     `json:"getAllAvailableBanks"`
		Banks     []string `json:"preferredBanks"`
	}{in.Reference, "PaySplit Sandbox", "NGN", c.contractCode, email, "John Doe", sampleBVN, false, []string{in.PreferredBank}}
	var result ReservedAccount
	if err := c.do(ctx, http.MethodPost, reservedPath, token, payload, &result); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.HTTPStatus == 401 {
			c.invalidateToken(token)
		}
		return nil, err
	}
	if err := c.validate(&result, in.Reference); err != nil {
		return nil, err
	}
	if result.Status != "ACTIVE" || len(result.Accounts) != 1 || result.Accounts[0].BankCode != in.PreferredBank {
		return nil, ErrInvalidResponse
	}
	return &result, nil
}

// GetReservedAccount retrieves all bank accounts for an existing reference.
// One retry is permitted for a read-only GET after token rejection.
func (c *Client) GetReservedAccount(ctx context.Context, reference string) (*ReservedAccount, error) {
	if c == nil || !referencePattern.MatchString(reference) {
		return nil, ErrInvalidInput
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return nil, err
		}
		var result ReservedAccount
		err = c.do(ctx, http.MethodGet, reservedPath+"/"+reference, token, nil, &result)
		if err != nil {
			var api *APIError
			if errors.As(err, &api) && api.HTTPStatus == 401 {
				c.invalidateToken(token)
				if attempt == 0 {
					continue
				}
			}
			return nil, err
		}
		if err := c.validate(&result, reference); err != nil {
			return nil, err
		}
		return &result, nil
	}
	return nil, ErrInvalidResponse
}
func (c *Client) validate(r *ReservedAccount, reference string) error {
	if r.AccountReference != reference || r.ContractCode != c.contractCode || r.ReservationReference == "" || r.Currency != "NGN" || strings.TrimSpace(r.AccountName) == "" || strings.TrimSpace(r.Status) == "" || len(r.Accounts) > 50 {
		return ErrInvalidResponse
	}
	if r.Status == "ACTIVE" && len(r.Accounts) == 0 {
		return ErrInvalidResponse
	}
	seen := map[string]bool{}
	for _, a := range r.Accounts {
		if !bankCodePattern.MatchString(a.BankCode) || !accountNumberPattern.MatchString(a.AccountNumber) || strings.TrimSpace(a.BankName) == "" || seen[a.BankCode+":"+a.AccountNumber] {
			return ErrInvalidResponse
		}
		seen[a.BankCode+":"+a.AccountNumber] = true
	}
	return nil
}
