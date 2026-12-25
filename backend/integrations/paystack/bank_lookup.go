package paystack

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var bankCodePattern = regexp.MustCompile(`^[0-9]{3,10}$`)
var bankNumberPattern = regexp.MustCompile(`^[0-9]{10}$`)

type Bank struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}
type BankResolution struct {
	Bank          Bank   `json:"bank"`
	AccountNumber string `json:"-"`
	AccountName   string `json:"accountName"`
}

func validBankText(s string, max int) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

// ListBanks follows the provider's cursor metadata rather than inferring
// continuation from the number of records on a page. Only eligible, unambiguous
// Nigerian bank records are selectable.
func (c *Client) ListBanks(ctx context.Context) ([]Bank, error) {
	byID := map[int64]Bank{}
	byCode := map[string]Bank{}
	ambiguous := map[string]bool{}
	badID := map[int64]bool{}
	seenCursor := map[string]bool{}
	cursor := ""
	count := 0
	for page := 1; page <= 50; page++ {
		var rows []struct {
			Bank
			Active   bool   `json:"active"`
			Deleted  bool   `json:"is_deleted"`
			Country  string `json:"country"`
			Currency string `json:"currency"`
			Type     string `json:"type"`
		}
		q := url.Values{"country": {"nigeria"}, "currency": {"NGN"}, "type": {"nuban"}, "perPage": {"100"}, "use_cursor": {"true"}}
		if cursor != "" {
			q.Set("next", cursor)
		}
		var meta json.RawMessage
		if err := c.getWithMeta(ctx, "/bank?"+q.Encode(), &rows, &meta); err != nil {
			return nil, fmt.Errorf("bank directory request: %w", err)
		}
		count += len(rows)
		if count > 5000 {
			return nil, fmt.Errorf("%w: bank directory too large", ErrInvalidResponse)
		}
		for _, r := range rows {
			if !r.Active || r.Deleted || !strings.EqualFold(r.Country, "Nigeria") || r.Currency != "NGN" || r.Type != "nuban" {
				continue
			}
			r.Name = strings.TrimSpace(r.Name)
			if r.ID <= 0 || !bankCodePattern.MatchString(r.Code) || !validBankText(r.Name, 120) {
				// Quarantine malformed records, including any valid-looking
				// record that shares their ID or code.
				if r.ID > 0 {
					badID[r.ID] = true
				}
				if bankCodePattern.MatchString(r.Code) {
					ambiguous[r.Code] = true
				}
				continue
			}
			if old, ok := byID[r.ID]; ok && old != r.Bank {
				badID[r.ID] = true
				ambiguous[old.Code] = true
				ambiguous[r.Code] = true
			}
			byID[r.ID] = r.Bank
			if old, ok := byCode[r.Code]; ok && old != r.Bank {
				ambiguous[r.Code] = true
			}
			byCode[r.Code] = r.Bank
		}
		var m struct {
			Next *string `json:"next"`
		}
		if len(meta) > 0 && string(meta) != "null" {
			if err := json.Unmarshal(meta, &m); err != nil {
				return nil, fmt.Errorf("%w: invalid bank cursor metadata", ErrInvalidResponse)
			}
			// An object with no next key is not evidence of a complete page.
			var keys map[string]json.RawMessage
			if json.Unmarshal(meta, &keys) != nil || keys["next"] == nil {
				return nil, fmt.Errorf("%w: missing next cursor", ErrInvalidResponse)
			}
		} else if cursor != "" || len(rows) == 100 {
			return nil, fmt.Errorf("%w: missing bank pagination metadata", ErrInvalidResponse)
		}
		if m.Next != nil && *m.Next != "" && *m.Next != "null" {
			next := *m.Next
			if len(next) > 2048 || strings.IndexFunc(next, unicode.IsControl) >= 0 || seenCursor[next] || len(rows) == 0 {
				return nil, fmt.Errorf("%w: invalid or repeated bank cursor", ErrInvalidResponse)
			}
			seenCursor[next] = true
			cursor = next
			continue
		}
		result := make([]Bank, 0, len(byCode))
		for code, b := range byCode {
			if !ambiguous[code] && !badID[b.ID] {
				result = append(result, b)
			}
		}
		if len(result) == 0 {
			return nil, fmt.Errorf("%w: no eligible Nigerian banks", ErrInvalidResponse)
		}
		sort.Slice(result, func(i, j int) bool {
			if result[i].Name == result[j].Name {
				return result[i].Code < result[j].Code
			}
			return result[i].Name < result[j].Name
		})
		return result, nil
	}
	return nil, fmt.Errorf("%w: bank pagination limit reached", ErrInvalidResponse)
}

// ResolveBankAccount correlates the returned number AND bank_id with the
// directory record. Test-key evidence is never evidence of live ownership.
func (c *Client) ResolveBankAccount(ctx context.Context, code, number string) (BankResolution, error) {
	if !bankCodePattern.MatchString(code) || !bankNumberPattern.MatchString(number) || number == "0000000000" {
		return BankResolution{}, ErrInvalidResponse
	}
	banks, err := c.ListBanks(ctx)
	if err != nil {
		return BankResolution{}, err
	}
	var bank Bank
	for _, b := range banks {
		if b.Code == code {
			bank = b
			break
		}
	}
	if bank.ID == 0 {
		return BankResolution{}, ErrInvalidResponse
	}
	return c.resolveAgainstBank(ctx, bank, number)
}

// resolveAgainstBank always asks Paystack to resolve and correlate the recipient.
func (c *Client) resolveAgainstBank(ctx context.Context, bank Bank, number string) (BankResolution, error) {
	var data struct {
		Number string `json:"account_number"`
		Name   string `json:"account_name"`
		BankID int64  `json:"bank_id"`
	}
	q := url.Values{"account_number": {number}, "bank_code": {bank.Code}}
	if err := c.get(ctx, "/bank/resolve?"+q.Encode(), &data); err != nil {
		return BankResolution{}, err
	}
	data.Name = strings.TrimSpace(data.Name)
	if data.Number != number || data.BankID != bank.ID || !validBankText(data.Name, 160) {
		return BankResolution{}, ErrInvalidResponse
	}
	return BankResolution{Bank: bank, AccountNumber: number, AccountName: data.Name}, nil
}

// SandboxFixtureLookup is an explicit limited directory for development when
// full directory retrieval is unavailable. The fixture bank code is documented
// by Paystack; ID 21 was observed in the successful sandbox resolve response.
// No real account or alternative fixture can use this path.
type SandboxFixtureLookup struct{ client *Client }

func NewSandboxFixtureLookup(c *Client) *SandboxFixtureLookup {
	return &SandboxFixtureLookup{client: c}
}
func (*SandboxFixtureLookup) BankDirectorySource() string { return "documented_sandbox_fixture" }
func (s *SandboxFixtureLookup) ListBanks(ctx context.Context) ([]Bank, error) {
	if s == nil || s.client == nil {
		return nil, ErrInvalidConfiguration
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []Bank{{ID: 21, Code: "057", Name: "Zenith Bank"}}, nil
}
func (s *SandboxFixtureLookup) ResolveBankAccount(ctx context.Context, code, number string) (BankResolution, error) {
	if code != "057" || number != "1000000001" {
		return BankResolution{}, ErrInvalidResponse
	}
	banks, err := s.ListBanks(ctx)
	if err != nil {
		return BankResolution{}, err
	}
	return s.client.resolveAgainstBank(ctx, banks[0], number)
}
