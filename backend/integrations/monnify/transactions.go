package monnify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const transactionQueryPath = "/api/v2/merchant/transactions/query"

var transactionReferencePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_|.:-]{0,199}$`)
var decimalNairaPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,2})?$`)

// Kobo decodes a non-negative NGN amount exactly, from a JSON string or number.
// Reject fractions of a kobo, exponents, negative amounts and overflow.
// A pointer to Kobo distinguishes an absent or null field from a real zero.
type Kobo int64

func (k *Kobo) UnmarshalJSON(raw []byte) error {
	text := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return ErrInvalidResponse
		}
	}
	if !decimalNairaPattern.MatchString(text) {
		return ErrInvalidResponse
	}
	parts := strings.SplitN(text, ".", 2)
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return ErrInvalidResponse
	}
	var fraction int64
	if len(parts) == 2 {
		fraction, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return ErrInvalidResponse
		}
		if len(parts[1]) == 1 {
			fraction *= 10
		}
	}
	if whole > (math.MaxInt64-fraction)/100 {
		return ErrInvalidResponse
	}
	*k = Kobo(whole*100 + fraction)
	return nil
}

type TransactionProduct struct {
	Reference string `json:"reference"`
	Type      string `json:"type"`
}
type TransactionDestination struct {
	BankCode      string `json:"bankCode"`
	AccountNumber string `json:"accountNumber"`
}

// Transaction is provider evidence, not a ledger entry. Do not log/serialize
// it wholesale: destination data can contain an account number.
type Transaction struct {
	Reference        string                  `json:"transactionReference"`
	PaymentReference string                  `json:"paymentReference"`
	Status           string                  `json:"paymentStatus"`
	Currency         string                  `json:"currencyCode"`
	Method           string                  `json:"paymentMethod"`
	AmountPaid       *Kobo                   `json:"amountPaid"`
	TotalPayable     *Kobo                   `json:"totalPayable"`
	SettlementAmount *Kobo                   `json:"settlementAmount"`
	PaidOn           string                  `json:"paidOn"`
	Product          *TransactionProduct     `json:"product"`
	Destination      *TransactionDestination `json:"destinationAccountInformation"`
}

// Provider accountDetails/accountPayments contain sender fields as well as
// destination fields. Only the explicitly named destination fields are used.
type transferAccountDetails struct {
	DestinationBankCode      string `json:"destinationBankCode"`
	DestinationAccountNumber string `json:"destinationAccountNumber"`
}

// decodeTransaction supports both documented currency spellings and the
// reserved-account transaction query shape. Contradictory evidence is rejected.
func decodeTransaction(raw json.RawMessage) (*Transaction, error) {
	type transactionAlias Transaction
	var wire struct {
		transactionAlias
		CurrencyAlias   string                   `json:"currency"`
		AccountDetails  *transferAccountDetails  `json:"accountDetails"`
		AccountPayments []transferAccountDetails `json:"accountPayments"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("%w: transaction field decoding failed", ErrInvalidResponse)
	}
	result := Transaction(wire.transactionAlias)
	if result.Currency != "" && wire.CurrencyAlias != "" && result.Currency != wire.CurrencyAlias {
		return nil, fmt.Errorf("%w: conflicting currency fields", ErrInvalidResponse)
	}
	if result.Currency == "" {
		result.Currency = wire.CurrencyAlias
	}
	merge := func(bank, number string) error {
		if bank == "" && number == "" {
			return nil
		}
		if result.Destination == nil {
			result.Destination = &TransactionDestination{}
		}
		d := result.Destination
		if (bank != "" && d.BankCode != "" && d.BankCode != bank) || (number != "" && d.AccountNumber != "" && d.AccountNumber != number) {
			return fmt.Errorf("%w: conflicting destination evidence", ErrInvalidResponse)
		}
		if bank != "" {
			d.BankCode = bank
		}
		if number != "" {
			d.AccountNumber = number
		}
		return nil
	}
	if wire.AccountDetails != nil {
		if err := merge(wire.AccountDetails.DestinationBankCode, wire.AccountDetails.DestinationAccountNumber); err != nil {
			return nil, err
		}
	}
	for _, payment := range wire.AccountPayments {
		if err := merge(payment.DestinationBankCode, payment.DestinationAccountNumber); err != nil {
			return nil, err
		}
	}
	return &result, nil
}

// GetTransaction performs a sandbox-only read, correlated by the exact provider
// transaction reference. At most one retry is made after a token rejection.
func (c *Client) GetTransaction(ctx context.Context, reference string) (*Transaction, error) {
	if c == nil || !transactionReferencePattern.MatchString(reference) {
		return nil, ErrInvalidInput
	}
	path := transactionQueryPath + "?" + url.Values{"transactionReference": {reference}}.Encode()
	for i := 0; i < 2; i++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return nil, err
		}
		var raw json.RawMessage
		err = c.do(ctx, http.MethodGet, path, token, nil, &raw)
		if err != nil {
			var api *APIError
			if errors.As(err, &api) && api.HTTPStatus == 401 {
				c.invalidateToken(token)
				if i == 0 {
					continue
				}
			}
			return nil, err
		}
		result, err := decodeTransaction(raw)
		if err != nil {
			return nil, err
		}
		switch {
		case result.Reference != reference:
			return nil, fmt.Errorf("%w: transaction reference mismatch", ErrInvalidResponse)
		case !transactionReferencePattern.MatchString(result.PaymentReference):
			return nil, fmt.Errorf("%w: missing or invalid payment reference", ErrInvalidResponse)
		case result.Currency != "NGN":
			return nil, fmt.Errorf("%w: missing or unsupported currency", ErrInvalidResponse)
		case strings.TrimSpace(result.Status) == "":
			return nil, fmt.Errorf("%w: missing payment status", ErrInvalidResponse)
		case result.Status == "PAID" && (result.AmountPaid == nil || *result.AmountPaid <= 0 || strings.TrimSpace(result.Method) == ""):
			return nil, fmt.Errorf("%w: paid transaction missing amount or method", ErrInvalidResponse)
		}
		return result, nil
	}
	return nil, ErrInvalidResponse
}

// DepositEvidence deliberately does not authorize a credit. Even a matching
// paid deposit still needs account ownership, idempotency, fee/settlement
// policy and ledger posting in the application service.
type DepositEvidence struct {
	PaidAmountMatches  bool
	ProductMatches     bool
	DestinationMatches bool
}

// CheckProbeDeposit checks the isolated reservation and one of its accounts.
// Missing provider association data stays false; contradictory data is an error.
// expected is the amount chosen by the operator in the sandbox simulator.
func CheckProbeDeposit(t *Transaction, r *ReservedAccount, bankCode string, expected Kobo) (DepositEvidence, error) {
	var e DepositEvidence
	if t == nil || r == nil || r.Status != "ACTIVE" || r.Currency != "NGN" || !strings.HasPrefix(r.AccountReference, "paysplit-probe-") || expected <= 0 || !bankCodePattern.MatchString(bankCode) {
		return e, ErrInvalidInput
	}
	var account *BankAccount
	for i := range r.Accounts {
		if r.Accounts[i].BankCode == bankCode {
			if account != nil {
				return e, ErrInvalidResponse
			}
			account = &r.Accounts[i]
		}
	}
	if account == nil || !accountNumberPattern.MatchString(account.AccountNumber) {
		return e, ErrInvalidInput
	}
	e.PaidAmountMatches = t.Status == "PAID" && t.Currency == "NGN" && t.Method == "ACCOUNT_TRANSFER" && t.AmountPaid != nil && *t.AmountPaid == expected
	if t.Product != nil && (t.Product.Reference != "" || t.Product.Type != "") {
		if t.Product.Reference != "" && t.Product.Reference != r.AccountReference || t.Product.Type != "" && t.Product.Type != "RESERVED_ACCOUNT" {
			return DepositEvidence{}, ErrInvalidResponse
		}
		e.ProductMatches = t.Product.Reference == r.AccountReference && t.Product.Type == "RESERVED_ACCOUNT"
	}
	if t.Destination != nil && (t.Destination.BankCode != "" || t.Destination.AccountNumber != "") {
		if t.Destination.BankCode != "" && t.Destination.BankCode != bankCode {
			return DepositEvidence{}, ErrInvalidResponse
		}
		// A masked or absent account number is not proof of a match.
		n := t.Destination.AccountNumber
		if accountNumberPattern.MatchString(n) && n != account.AccountNumber {
			return DepositEvidence{}, ErrInvalidResponse
		}
		e.DestinationMatches = t.Destination.BankCode == bankCode && n == account.AccountNumber
	}
	return e, nil
}
