package ledger

import (
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestValidateEntries(t *testing.T) {
	tests := []struct {
		name    string
		entries []EntryInput
		wantErr string
	}{
		{
			name: "valid balanced journal",
			entries: []EntryInput{
				{
					AccountID:  uuid.New(),
					Side:       "debit",
					AmountKobo: 10000,
				},
				{
					AccountID:  uuid.New(),
					Side:       "credit",
					AmountKobo: 10000,
				},
			},
		},
		{
			name: "journal with only one entry",
			entries: []EntryInput{
				{
					AccountID:  uuid.New(),
					Side:       "debit",
					AmountKobo: 10000,
				},
			},
			wantErr: "at least two entries",
		},
		{
			name: "unbalanced journal",
			entries: []EntryInput{
				{
					AccountID:  uuid.New(),
					Side:       "debit",
					AmountKobo: 10000,
				},
				{
					AccountID:  uuid.New(),
					Side:       "credit",
					AmountKobo: 9000,
				},
			},
			wantErr: "unbalanced journal",
		},
		{
			name: "invalid entry side",
			entries: []EntryInput{
				{
					AccountID:  uuid.New(),
					Side:       "debit",
					AmountKobo: 10000,
				},
				{
					AccountID:  uuid.New(),
					Side:       "invalid",
					AmountKobo: 10000,
				},
			},
			wantErr: "invalid side",
		},
		{
			name: "zero amount",
			entries: []EntryInput{
				{
					AccountID:  uuid.New(),
					Side:       "debit",
					AmountKobo: 0,
				},
				{
					AccountID:  uuid.New(),
					Side:       "credit",
					AmountKobo: 10000,
				},
			},
			wantErr: "positive amount",
		},
		{
			name: "debit total overflow",
			entries: []EntryInput{
				{
					AccountID:  uuid.New(),
					Side:       "debit",
					AmountKobo: math.MaxInt64,
				},
				{
					AccountID:  uuid.New(),
					Side:       "debit",
					AmountKobo: 1,
				},
				{
					AccountID:  uuid.New(),
					Side:       "credit",
					AmountKobo: math.MaxInt64,
				},
			},
			wantErr: "debit total exceeds",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateEntries(tt.entries)

			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got: %v", err)
				}
				return
			}

			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}

			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf(
					"expected error containing %q, got %q",
					tt.wantErr,
					err.Error(),
				)
			}
		})
	}
}
func TestValidateInputRequiresMatchingTransactionAmount(t *testing.T) {
	userID := uuid.New()

	input := PostInput{
		Transaction: TransactionInput{
			UserID:       userID,
			Reference:    "TEST-TXN-001",
			Type:         "fee",
			Status:       "succeeded",
			AmountKobo:   10000,
			CurrencyCode: "NGN",
		},
		Journal: JournalInput{
			Reference:    "TEST-JRN-001",
			Type:         "fee",
			CurrencyCode: "NGN",
		},
		Entries: []EntryInput{
			{
				AccountID:  uuid.New(),
				Side:       "debit",
				AmountKobo: 10000,
			},
			{
				AccountID:  uuid.New(),
				Side:       "credit",
				AmountKobo: 10000,
			},
		},
	}

	// A matching transaction and journal should be accepted.
	if err := validateInput(input); err != nil {
		t.Fatalf("expected valid input, got: %v", err)
	}

	// Change the transaction amount without changing the journal.
	input.Transaction.AmountKobo = 9000

	err := validateInput(input)

	if err == nil {
		t.Fatal("expected an error for mismatched transaction and journal amounts")
	}

	if !strings.Contains(err.Error(), "must equal journal amount") {
		t.Fatalf("unexpected error: %v", err)
	}
}
