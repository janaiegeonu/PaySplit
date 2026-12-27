package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

type passwordChangeInput struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
	ConfirmPassword string `json:"confirmPassword"`
	Confirm         bool   `json:"confirm"`
}

// This local release accepts a conservative subset of registration passwords.
// Do not trim passwords, silently truncate bytes, or change the hashing algorithm.
func passwordChangeValid(s string) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) < minPasswordLength || len(s) > 72 || strings.TrimSpace(s) != s {
		return false
	}
	var upper, lower, digit, symbol bool
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
		upper = upper || unicode.IsUpper(r)
		lower = lower || unicode.IsLower(r)
		digit = digit || unicode.IsDigit(r)
		symbol = symbol || unicode.IsPunct(r) || unicode.IsSymbol(r)
	}
	return upper && lower && digit && symbol
}
func decodePasswordChange(w http.ResponseWriter, r *http.Request) (passwordChangeInput, error) {
	var v passwordChangeInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil {
		return v, errors.New("Invalid password change request")
	}
	var extra any
	if d.Decode(&extra) != io.EOF || !v.Confirm || v.CurrentPassword == "" || len(v.CurrentPassword) > 512 || !utf8.ValidString(v.CurrentPassword) {
		return v, errors.New("Current password and explicit confirmation are required")
	}
	if v.NewPassword != v.ConfirmPassword || v.NewPassword == v.CurrentPassword || !passwordChangeValid(v.NewPassword) {
		return v, errors.New("Use a different matching password: 8 or more characters, up to 72 bytes, with uppercase, lowercase, number and symbol")
	}
	return v, nil
}
