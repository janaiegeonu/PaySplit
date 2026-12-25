package kyc

import (
	"errors"
	"strings"
)

var (
	ErrUnsupportedCountry = errors.New(
		"Identity verification is not available for this country",
	)

	ErrIdentityTypeRequired = errors.New(
		"Identity type is required",
	)

	ErrUnsupportedIdentityType = errors.New(
		"The selected identity type is not supported",
	)
)

// SupportedIdentityTypes returns the available identity
// verification methods for a particular country.
func SupportedIdentityTypes(countryCode string) []IdentityType {

	countryCode = strings.ToUpper(
		strings.TrimSpace(countryCode),
	)

	switch countryCode {

	case "NG":
		return []IdentityType{
			IdentityBVN,
			IdentityNIN,
		}

	default:
		return []IdentityType{}
	}
}

// ValidateIdentityType confirms that the selected
// identity method is supported in the user's country.
func ValidateIdentityType(
	countryCode string,
	identityType string,
) (IdentityType, error) {

	countryCode = strings.ToUpper(
		strings.TrimSpace(countryCode),
	)

	identityType = strings.ToLower(
		strings.TrimSpace(identityType),
	)

	supportedTypes := SupportedIdentityTypes(countryCode)

	if len(supportedTypes) == 0 {
		return "", ErrUnsupportedCountry
	}

	if identityType == "" {
		return "", ErrIdentityTypeRequired
	}

	selectedType := IdentityType(identityType)

	for _, supportedType := range supportedTypes {

		if selectedType == supportedType {
			return selectedType, nil
		}
	}

	return "", ErrUnsupportedIdentityType
}
