package auth

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

type accountManagementInput struct {
	FirstName       string `json:"firstName"`
	LastName        string `json:"lastName"`
	CurrentPassword string `json:"currentPassword"`
	Confirm         bool   `json:"confirm"`
}

func accountManagementOrigin(r *http.Request) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if approved, _ := r.Context().Value(hostedAccountMutationKey{}).(bool); approved {
		return true
	}
	switch r.Header.Get("Origin") {
	case "http://localhost:5173", "http://localhost:4173", "http://localhost:8080", "http://127.0.0.1:5173", "http://127.0.0.1:4173", "http://127.0.0.1:8080":
		return true
	}
	return false
}

func accountManagementName(s string) bool {
	if !utf8.ValidString(s) || len(s) > 100 || strings.TrimSpace(s) != s || s == "" {
		return false
	}
	letters := 0
	for _, c := range s {
		if unicode.IsLetter(c) {
			letters++
			continue
		}
		if unicode.IsMark(c) || c == ' ' || c == '-' || c == '\'' || c == '\u2019' {
			continue
		}
		return false
	}
	return letters > 0
}

func decodeAccountManagement(w http.ResponseWriter, r *http.Request, names bool) (accountManagementInput, error) {
	var v accountManagementInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil {
		return v, errors.New("Invalid request")
	}
	var extra any
	if d.Decode(&extra) != io.EOF || !v.Confirm || len(v.CurrentPassword) == 0 || len(v.CurrentPassword) > 72 || !utf8.ValidString(v.CurrentPassword) {
		return v, errors.New("Current password and explicit confirmation are required")
	}
	if names {
		v.FirstName = strings.TrimSpace(v.FirstName)
		v.LastName = strings.TrimSpace(v.LastName)
		if !accountManagementName(v.FirstName) || !accountManagementName(v.LastName) {
			return v, errors.New("Enter valid first and last names")
		}
	} else if v.FirstName != "" || v.LastName != "" {
		return v, errors.New("Unexpected name fields")
	}
	return v, nil
}
