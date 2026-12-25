package salarypayments

import (
	"errors"
	"sort"
	"time"
)

const maxSplitRules = 500

var ErrSplitFunds = errors.New("synthetic receipt funding cannot be safely established")
var ErrSplitState = errors.New("split state is unavailable or inconsistent")

type splitRule struct {
	ID, Name, DestinationType, DestinationID, DestinationName, AllocationType string
	Fixed                                                                     *int64
	Points                                                                    *int32
	Priority                                                                  int16
	Sequence                                                                  int64
	WalletAccount                                                             string
	PayoutBank                                                                string
	PayoutCipher                                                              []byte
	PayoutCap                                                                 int64
}

type SplitAllocation struct {
	ID              string  `json:"id"`
	RuleID          string  `json:"ruleId"`
	RuleName        string  `json:"ruleName"`
	DestinationType string  `json:"destinationType"`
	DestinationID   string  `json:"destinationId"`
	DestinationName string  `json:"destinationName"`
	AllocationType  string  `json:"allocationType"`
	Fixed           *int64  `json:"fixedAmountKobo"`
	Points          *int32  `json:"percentageBasisPoints"`
	Priority        int16   `json:"priority"`
	Order           int     `json:"executionOrder"`
	Requested       int64   `json:"requestedAmountKobo"`
	AvailableBefore int64   `json:"availableBeforeKobo"`
	Allocated       int64   `json:"allocatedAmountKobo"`
	Status          string  `json:"status"`
	Reason          *string `json:"failureReason"`
	TransactionID   *string `json:"transactionId"`
	PayoutState     *string `json:"payoutState,omitempty"`
	FeeReserved     int64   `json:"feeReservedKobo"`
	FeePaid         int64   `json:"feePaidKobo"`
}

type SplitResult struct {
	ID                string            `json:"id"`
	SalaryPaymentID   string            `json:"salaryPaymentId"`
	Status            string            `json:"status"`
	PercentageBasis   int64             `json:"percentageBasisKobo"`
	SalaryAmount      int64             `json:"salaryAmountKobo"`
	WalletTotal       int64             `json:"walletAllocatedKobo"`
	BeneficiaryTotal  int64             `json:"beneficiaryTransferredKobo"`
	ReservedTotal     int64             `json:"reservedPayoutKobo"`
	PayoutFees        int64             `json:"payoutFeesKobo"`
	Remaining         int64             `json:"remainingSalaryKobo"`
	Allocations       []SplitAllocation `json:"allocations"`
	NoApplicableRules bool              `json:"noApplicableRules"`
	CompletedAt       *time.Time        `json:"completedAt"`
	Simulated         bool              `json:"simulated"`
	Replayed          bool              `json:"replayed"`
	Currency          string            `json:"currency"`
	ExecutionType     string            `json:"executionType"`
}

// planSplit is pure: all values are kobo; percentage rounds down to whole kobo.
// Only the local wallet movement is enabled. Beneficiary failures never reserve funds.
func planSplit(amount int64, rules []splitRule) (SplitResult, error) {
	return planSplitAvailable(amount, amount, rules)
}
func planSplitAvailable(amount, available int64, rules []splitRule) (SplitResult, error) {
	if available <= 0 || available > amount || amount <= 0 || amount > MaxPayinKobo || len(rules) > maxSplitRules {
		return SplitResult{}, ErrSplitState
	}
	rules = append([]splitRule(nil), rules...)
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Priority == rules[j].Priority {
			return rules[i].Sequence < rules[j].Sequence
		}
		return rules[i].Priority < rules[j].Priority
	})
	out := SplitResult{SalaryAmount: available, PercentageBasis: amount, Remaining: available, Allocations: []SplitAllocation{}, Simulated: true, Currency: "NGN", ExecutionType: "automatic", NoApplicableRules: len(rules) == 0}
	seen := map[string]bool{}
	seq := map[int64]bool{}
	dest := map[string]bool{}
	successes := 0
	pending := 0
	for i, r := range rules {
		key := r.DestinationType + ":" + r.DestinationID
		if r.ID == "" || r.Name == "" || r.DestinationID == "" || r.DestinationName == "" || seen[r.ID] || seq[r.Sequence] || dest[key] || r.Sequence <= 0 || r.Priority < 1 || r.Priority > 10 || (r.DestinationType != "wallet" && r.DestinationType != "beneficiary") {
			return SplitResult{}, ErrSplitState
		}
		seen[r.ID] = true
		seq[r.Sequence] = true
		dest[key] = true
		a := SplitAllocation{RuleID: r.ID, RuleName: r.Name, DestinationType: r.DestinationType, DestinationID: r.DestinationID, DestinationName: r.DestinationName, AllocationType: r.AllocationType, Fixed: r.Fixed, Points: r.Points, Priority: r.Priority, Order: i + 1, AvailableBefore: out.Remaining}
		switch r.AllocationType {
		case "fixed":
			if r.Fixed == nil || *r.Fixed <= 0 || *r.Fixed > 9007199254740991 || r.Points != nil {
				return SplitResult{}, ErrSplitState
			}
			a.Requested = *r.Fixed
		case "percentage":
			if r.Points == nil || *r.Points < 1 || *r.Points > 10000 || r.Fixed != nil {
				return SplitResult{}, ErrSplitState
			}
			a.Requested = amount * int64(*r.Points) / 10000
		default:
			return SplitResult{}, ErrSplitState
		}
		fail := func(status, reason string) { a.Status = status; a.Reason = &reason }
		switch {
		case a.Requested == 0:
			fail("failed", "rounded_to_zero_kobo")
		case a.Requested > out.Remaining:
			fail("skipped_insufficient_funds", "insufficient_funds")
		case r.DestinationType == "beneficiary":
			if r.PayoutBank == "" {
				fail("failed", "beneficiary_payout_not_enabled")
			} else if r.PayoutCap < 0 || r.PayoutCap > 100000 || a.Requested+r.PayoutCap > out.Remaining {
				fail("skipped_insufficient_funds", "insufficient_funds_including_fee_reserve")
			} else {
				a.Status = "pending_confirmation"
				a.Allocated = a.Requested
				a.FeeReserved = r.PayoutCap
				out.Remaining -= a.Requested + r.PayoutCap
				out.ReservedTotal += a.Requested + r.PayoutCap
				pending++
			}
		case r.WalletAccount == "":
			fail("failed", "wallet_ledger_unavailable")
		default:
			a.Status = "successful"
			a.Allocated = a.Requested
			out.Remaining -= a.Allocated
			out.WalletTotal += a.Allocated
			successes++
		}
		out.Allocations = append(out.Allocations, a)
	}
	switch {
	case pending > 0:
		out.Status = "processing"
	case successes == len(rules):
		out.Status = "successful"
	case successes == 0:
		out.Status = "failed"
	default:
		out.Status = "partially_completed"
	}
	return out, nil
}
