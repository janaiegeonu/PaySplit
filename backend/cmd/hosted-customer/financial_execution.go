package main

import (
	"errors"
	"strconv"
)

// Empty/zero is off. Payouts are a second independent opt-in, never implied.
func executionConfig(raw, payoutRaw, feePolicy, capRaw string, config bool) (bool, int64, error) {
	if (raw != "" && raw != "0" && raw != "1") || (payoutRaw != "" && payoutRaw != "0" && payoutRaw != "1") {
		return false, 0, errors.New("invalid hosted execution flags")
	}
	if raw != "1" {
		if payoutRaw == "1" {
			return false, 0, errors.New("payouts require hosted receipt processing")
		}
		return false, 0, nil
	}
	if !config || feePolicy != "deduct_provider_fee_sandbox" {
		return false, 0, errors.New("hosted execution requires financial configuration and explicit sandbox fee policy")
	}
	if payoutRaw != "1" {
		return true, 0, nil
	}
	cap, err := strconv.ParseInt(capRaw, 10, 64)
	if err != nil || cap < 1 || cap > 100000 {
		return false, 0, errors.New("sandbox payout fee cap must be 1-100000 kobo")
	}
	return true, cap, nil
}
