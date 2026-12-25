package salarypayments

import (
	"errors"
	"regexp"
	"time"
)

const MaxPayinKobo int64 = 1000000000 // NGN 10 million, development safety limit
var (
	ErrInvalid           = errors.New("invalid synthetic pay-in input")
	ErrUnavailable       = errors.New("sandbox salary account unavailable")
	ErrConflict          = errors.New("payment reference already used with different details or inconsistent receipt")
	ErrUnsafeEnvironment = errors.New("local development database and explicit sandbox mode required")
	referencePattern     = regexp.MustCompile(`^sim-[a-zA-Z0-9_-]{1,64}$`)
)

type Receipt struct {
	ID            string    `json:"id"`
	Reference     string    `json:"reference"`
	TransactionID string    `json:"transactionId"`
	JournalID     string    `json:"journalId"`
	FeeKobo       int64     `json:"feeKobo"`
	NetKobo       int64     `json:"netKobo"`
	AmountKobo    int64     `json:"amountKobo"`
	Currency      string    `json:"currency"`
	ReceivedAt    time.Time `json:"receivedAt"`
	Status        string    `json:"status"`
	Provider      string    `json:"provider"`
	Environment   string    `json:"environment"`
	PaymentOrigin string    `json:"paymentOrigin"`
	Replayed      bool      `json:"replayed"`
	Simulated     bool      `json:"simulated"`
}

func Validate(reference string, amount int64) error {
	if !referencePattern.MatchString(reference) || amount <= 0 || amount > MaxPayinKobo {
		return ErrInvalid
	}
	return nil
}
func AllowedEnvironment(env string) bool {
	return env == "development" || env == "local" || env == "test"
}
func AllowedDatabase(host, database string) bool {
	return (host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "/var/run/postgresql") && (database == "paysplit_dev" || database == "paysplit_test")
}
