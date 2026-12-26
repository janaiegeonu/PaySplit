package txmail

import (
	"errors"
	"strings"
	"time"
)

const hostedDailyCap = 30
const hostedBatchLimit = 5

// Separate delivery opt-in for up to ten consenting assessment testers.
// Open customer registration does not authorize automated financial email delivery.
func HostedDeliveryConfig(flag, raw, cutoff string, now time.Time) ([]string, time.Time, error) {
	if flag == "" || flag == "0" {
		return nil, time.Time{}, nil
	}
	if flag != "1" {
		return nil, time.Time{}, errors.New("invalid hosted transactional email flag")
	}
	values := strings.Split(raw, ",")
	if len(values) < 1 || len(values) > 10 {
		return nil, time.Time{}, errors.New("one to ten exact test recipient emails required")
	}
	emails := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if _, err := Mailbox(v); err != nil {
			return nil, time.Time{}, errors.New("invalid hosted transactional email recipient")
		}
		if !seen[v] {
			emails = append(emails, v)
			seen[v] = true
		}
	}
	since, err := time.Parse(time.RFC3339, cutoff)
	if err != nil || since.After(now) {
		return nil, time.Time{}, errors.New("hosted email cutoff must be a fixed nonfuture RFC3339 timestamp")
	}
	return emails, since, nil
}
