package salaryschedule

import (
	"errors"
	"time"
	_ "time/tzdata" // Keep Nigerian calendar calculations available in minimal containers.
)

var ErrInvalidDay = errors.New("expectedSalaryDay must be an integer from 1 to 31")

// Schedule contains estimates only. It is never evidence of a payment or split.
type Schedule struct {
	ExpectedSalaryDay        *int    `json:"expectedSalaryDay"`
	NextExpectedSalaryDate   *string `json:"nextExpectedSalaryDate"`
	NextExpectedSplitDate    *string `json:"nextExpectedSplitDate"`
	CurrentMonthExpectedDate *string `json:"currentMonthExpectedDate"`
	CurrentMonthDateReached  bool    `json:"currentMonthDateReached"`
	ProfileExists            bool    `json:"profileExists"`
	Status                   string  `json:"status"`
	Timezone                 string  `json:"timezone"`
	IsEstimate               bool    `json:"isEstimate"`
	ReceiptStatus            string  `json:"receiptStatus"`
	Notice                   string  `json:"notice"`
}

func validateDay(day int) error {
	if day < 1 || day > 31 {
		return ErrInvalidDay
	}
	return nil
}

func monthDate(year int, month time.Month, day int, loc *time.Location) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
	if day > last {
		day = last
	}
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

func makeSchedule(day *int, hasProfile bool, now time.Time, loc *time.Location) (Schedule, error) {
	result := Schedule{ProfileExists: hasProfile, Status: "not_configured", Timezone: loc.String(), IsEstimate: true, ReceiptStatus: "not_checked", Notice: "Estimated dates only. A confirmed available salary payment is required before splitting."}
	if !hasProfile {
		result.Status = "profile_required"
		return result, nil
	}
	if day == nil {
		return result, nil
	}
	if err := validateDay(*day); err != nil {
		return Schedule{}, err
	}
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	current := monthDate(today.Year(), today.Month(), *day, loc)
	next := current
	if today.After(current) {
		next = monthDate(today.Year(), today.Month()+1, *day, loc)
	}
	currentText, nextText := current.Format(time.DateOnly), next.Format(time.DateOnly)
	result.ExpectedSalaryDay = day
	result.CurrentMonthExpectedDate = &currentText
	result.NextExpectedSalaryDate = &nextText
	result.NextExpectedSplitDate = &nextText
	result.CurrentMonthDateReached = !today.Before(current)
	result.Status = "upcoming"
	if result.CurrentMonthDateReached {
		result.Status = "expected_date_reached"
	}
	return result, nil
}
