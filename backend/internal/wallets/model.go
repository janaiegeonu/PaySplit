package wallets

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxTargetKobo int64 = 9007199254740991 // exact integer range in JavaScript
var ErrNotFound = errors.New("wallet not found or unavailable for editing")
var validID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Input struct {
	Name             string `json:"name"`
	Category         string `json:"category"`
	TargetAmountKobo *int64 `json:"targetAmountKobo"`
	Description      string `json:"description"`
}

type Wallet struct {
	ID                   string    `json:"id"`
	Name                 string    `json:"name"`
	Category             string    `json:"category"`
	TargetAmountKobo     *int64    `json:"targetAmountKobo"`
	Description          string    `json:"description"`
	Status               string    `json:"status"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
	Currency             string    `json:"currency"`
	AvailableBalanceKobo *int64    `json:"availableBalanceKobo"`
	BalanceStatus        string    `json:"balanceStatus"`
}

// This configuration-only API deliberately does not claim an authoritative
// balance. The next stage will read it from the existing ledger.
func (w Wallet) response() Wallet {
	w.Currency = "NGN"
	w.AvailableBalanceKobo = nil
	w.BalanceStatus = "not_integrated"
	return w
}

func normalize(in Input) (Input, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Category = strings.ToLower(strings.TrimSpace(in.Category))
	in.Description = strings.TrimSpace(in.Description)
	if !validText(in.Name, 1, 100, false) {
		return Input{}, errors.New("name must contain 1 to 100 characters without control characters")
	}
	switch in.Category {
	case "savings", "emergency", "rent", "bills", "education", "travel", "investment", "other":
	default:
		return Input{}, errors.New("unsupported wallet category")
	}
	if !validText(in.Description, 0, 500, true) {
		return Input{}, errors.New("description must contain at most 500 characters")
	}
	if in.TargetAmountKobo != nil && (*in.TargetAmountKobo < 1 || *in.TargetAmountKobo > MaxTargetKobo) {
		return Input{}, errors.New("targetAmountKobo must be a positive integer within the supported range, or null")
	}
	return in, nil
}

func validText(s string, min, max int, multiline bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	n := utf8.RuneCountInString(s)
	if n < min || n > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t')) {
			return false
		}
	}
	return true
}
