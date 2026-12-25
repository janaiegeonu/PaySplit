package kyc

import (
	"errors"
	"testing"
)

func TestSupportedIdentityTypes(t *testing.T) {

	types := SupportedIdentityTypes("NG")

	if len(types) != 2 {
		t.Fatalf(
			"Expected 2 identity types, got %d",
			len(types),
		)
	}

	if types[0] != IdentityBVN {
		t.Error("Expected BVN to be supported")
	}

	if types[1] != IdentityNIN {
		t.Error("Expected NIN to be supported")
	}

	unsupportedTypes := SupportedIdentityTypes("US")

	if len(unsupportedTypes) != 0 {
		t.Error(
			"Unsupported country should have no identity options",
		)
	}
}

func TestValidateIdentityType(t *testing.T) {

	tests := []struct {
		name         string
		country      string
		identityType string
		expectedType IdentityType
		expectedErr  error
	}{
		{
			name:         "Nigeria BVN",
			country:      "NG",
			identityType: "bvn",
			expectedType: IdentityBVN,
		},
		{
			name:         "Nigeria NIN",
			country:      "NG",
			identityType: "nin",
			expectedType: IdentityNIN,
		},
		{
			name:         "Normalize uppercase identity type",
			country:      "NG",
			identityType: "BVN",
			expectedType: IdentityBVN,
		},
		{
			name:         "Normalize whitespace and country",
			country:      " ng ",
			identityType: " NIN ",
			expectedType: IdentityNIN,
		},
		{
			name:         "Missing identity type",
			country:      "NG",
			identityType: "",
			expectedErr:  ErrIdentityTypeRequired,
		},
		{
			name:         "Unsupported identity type",
			country:      "NG",
			identityType: "passport",
			expectedErr:  ErrUnsupportedIdentityType,
		},
		{
			name:         "Unsupported country",
			country:      "US",
			identityType: "bvn",
			expectedErr:  ErrUnsupportedCountry,
		},
		{
			name:         "Missing country",
			country:      "",
			identityType: "bvn",
			expectedErr:  ErrUnsupportedCountry,
		},
		{
			name:         "Multiple identity types rejected",
			country:      "NG",
			identityType: "bvn,nin",
			expectedErr:  ErrUnsupportedIdentityType,
		},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			result, err := ValidateIdentityType(
				tt.country,
				tt.identityType,
			)

			if tt.expectedErr != nil {

				if !errors.Is(err, tt.expectedErr) {

					t.Fatalf(
						"Expected error %v, got %v",
						tt.expectedErr,
						err,
					)
				}

				return
			}

			if err != nil {

				t.Fatalf(
					"Unexpected error: %v",
					err,
				)
			}

			if result != tt.expectedType {

				t.Errorf(
					"Expected %q, got %q",
					tt.expectedType,
					result,
				)
			}
		})
	}
}
