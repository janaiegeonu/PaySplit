package emailprefs

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
)

// These fields are optional financial emails only. Mandatory account notices
// are deliberately not included in the mutation contract.
type Preferences struct {
	SalaryReceived   bool `json:"salaryReceived"`
	WalletReceipts   bool `json:"walletReceipts"`
	AllocationAlerts bool `json:"allocationAlerts"`
	MonthlySummary   bool `json:"monthlySummary"`
}

func decode(w http.ResponseWriter, r *http.Request) (Preferences, error) {
	var p Preferences
	var v struct {
		SalaryReceived   *bool `json:"salaryReceived"`
		WalletReceipts   *bool `json:"walletReceipts"`
		AllocationAlerts *bool `json:"allocationAlerts"`
		MonthlySummary   *bool `json:"monthlySummary"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil || v.SalaryReceived == nil || v.WalletReceipts == nil || v.AllocationAlerts == nil || v.MonthlySummary == nil {
		return p, errors.New("all four boolean preferences required")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return p, errors.New("one JSON object required")
	}
	return Preferences{*v.SalaryReceived, *v.WalletReceipts, *v.AllocationAlerts, *v.MonthlySummary}, nil
}
func mutationAllowed(r *http.Request) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return false
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	switch r.Header.Get("Origin") {
	case "http://localhost:5173", "http://localhost:4173", "http://localhost:8080", "http://127.0.0.1:5173", "http://127.0.0.1:4173", "http://127.0.0.1:8080":
		return true
	default:
		return false
	}
}
