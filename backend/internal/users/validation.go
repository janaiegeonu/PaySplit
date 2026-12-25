package users

import (
	"errors"
	"regexp"
	"strings"
)

var (
	ErrCountryRequired = errors.New(
		"Country is required",
	)

	ErrUnsupportedCountry = errors.New(
		"The selected country is not currently supported",
	)

	ErrPhoneRequired = errors.New(
		"Phone number is required",
	)

	ErrInvalidPhone = errors.New(
		"Enter a valid Nigerian mobile phone number",
	)
)

// Nigerian mobile number format in international notation.
var nigerianPhonePattern = regexp.MustCompile(
	`^\+234[789][0-9]{9}$`,
)

// ValidateProfile validates and normalizes profile inputs.
func ValidateProfile(
	countryCode string,
	phoneNumber string,
) (string, string, error) {

	countryCode = strings.ToUpper(
		strings.TrimSpace(countryCode),
	)

	phoneNumber = strings.TrimSpace(phoneNumber)

	if countryCode == "" {
		return "", "", ErrCountryRequired
	}

	if phoneNumber == "" {
		return "", "", ErrPhoneRequired
	}

	switch countryCode {

	case "NG":
		normalizedPhone, err := normalizeNigerianPhone(
			phoneNumber,
		)

		if err != nil {
			return "", "", err
		}

		return countryCode, normalizedPhone, nil

	default:
		return "", "", ErrUnsupportedCountry
	}
}

// normalizeNigerianPhone converts supported Nigerian
// mobile number formats into international E.164 format.
func normalizeNigerianPhone(
	phoneNumber string,
) (string, error) {

	// Remove common formatting characters.
	replacer := strings.NewReplacer(
		" ", "",
		"-", "",
		"(", "",
		")", "",
	)

	phoneNumber = replacer.Replace(
		strings.TrimSpace(phoneNumber),
	)

	switch {

	// Local format: 08012345678
	case strings.HasPrefix(phoneNumber, "0") &&
		len(phoneNumber) == 11:

		phoneNumber = "+234" + phoneNumber[1:]

	// Country code without plus: 2348012345678
	case strings.HasPrefix(phoneNumber, "234") &&
		len(phoneNumber) == 13:

		phoneNumber = "+" + phoneNumber

	// National number without leading zero.
	case len(phoneNumber) == 10:

		phoneNumber = "+234" + phoneNumber
	}

	if !nigerianPhonePattern.MatchString(phoneNumber) {
		return "", ErrInvalidPhone
	}

	return phoneNumber, nil
}
