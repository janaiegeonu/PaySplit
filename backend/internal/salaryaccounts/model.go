package salaryaccounts

import (
	"errors"
	"fmt"
	"strings"
)

const (
	simulatorProvider = "local_sandbox"
	simulatorBankCode = "SIMULATOR"
	simulatorBankName = "PaySplit Simulator (not a bank)"
	simulatorNotice   = "Simulation only. Do not send real funds or share these details with an employer."
)

var (
	ErrHostedProvisionLimit = errors.New("Hosted sandbox salary account limit reached; contact the assessment operator")
	ErrUnavailable          = errors.New("Salary account service is unavailable")
	ErrAccountConflict      = errors.New("Existing salary account requires review")
	ErrConsentRequired      = errors.New("Explicit sandbox account consent is required")
)

// syntheticAccountNumber is a local reference, never a bank-issued NUBAN.
func syntheticAccountNumber(sequence int64) (string, error) {
	if sequence < 1 || sequence > 9999999 {
		return "", ErrUnavailable
	}
	return fmt.Sprintf("000%07d", sequence), nil
}

func validSyntheticAccountNumber(number string) bool {
	if len(number) != 10 || !strings.HasPrefix(number, "000") || number == "0000000000" {
		return false
	}
	for _, c := range number {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func accountContext(userID, accountID string) []byte {
	return []byte("paysplit:salary-account:v1:" + userID + ":" + accountID)
}

func simulatorEnabled(appEnv string) bool {
	switch strings.ToLower(strings.TrimSpace(appEnv)) {
	case "development", "dev", "local", "test":
		return true
	default:
		return false
	}
}
