package salaryschedule

import (
	"testing"
	"time"
)

func TestCalendarDates(t *testing.T) {
	loc, err := time.LoadLocation("Africa/Lagos")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		now           string
		day           int
		current, next string
		reached       bool
	}{
		{"2026-12-22T14:00:00+01:00", 25, "2026-12-25", "2026-12-25", false},
		{"2026-12-25T23:59:00+01:00", 25, "2026-12-25", "2026-12-25", true},
		{"2026-12-26T00:00:00+01:00", 25, "2026-12-25", "2027-01-25", true},
		{"2027-02-01T00:00:00+01:00", 31, "2027-02-28", "2027-02-28", false},
		{"2028-02-01T00:00:00+01:00", 31, "2028-02-29", "2028-02-29", false},
		{"2027-04-30T00:00:00+01:00", 31, "2027-04-30", "2027-04-30", true},
		{"2027-05-01T00:00:00+01:00", 31, "2027-05-31", "2027-05-31", false},
		{"2026-12-24T23:30:00Z", 25, "2026-12-25", "2026-12-25", true},
	} {
		t.Run(tc.now, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, tc.now)
			if err != nil {
				t.Fatal(err)
			}
			result, err := makeSchedule(&tc.day, true, now, loc)
			if err != nil {
				t.Fatal(err)
			}
			if *result.CurrentMonthExpectedDate != tc.current || *result.NextExpectedSalaryDate != tc.next || *result.NextExpectedSplitDate != tc.next || result.CurrentMonthDateReached != tc.reached || !result.IsEstimate || result.ReceiptStatus != "not_checked" {
				t.Fatalf("unexpected schedule: %+v", result)
			}
		})
	}
}
func TestUnsetAndInvalid(t *testing.T) {
	for _, profile := range []bool{true, false} {
		got, err := makeSchedule(nil, profile, time.Now(), time.UTC)
		if err != nil || got.NextExpectedSalaryDate != nil || got.ExpectedSalaryDay != nil || got.ProfileExists != profile {
			t.Fatalf("bad unset schedule: %+v %v", got, err)
		}
	}
	for _, day := range []int{-1, 0, 32, 100} {
		if _, err := makeSchedule(&day, true, time.Now(), time.UTC); err == nil {
			t.Fatalf("accepted %d", day)
		}
	}
}
