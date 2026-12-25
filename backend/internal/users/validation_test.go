package users

import (
	"errors"
	"testing"
)

func TestValidateProfile(t *testing.T) {

	tests := []struct {
		name        string
		country     string
		phone       string
		wantCountry string
		wantPhone   string
		wantErr     error
	}{
		{
			name:        "Valid local phone number",
			country:     "NG",
			phone:       "08012345678",
			wantCountry: "NG",
			wantPhone:   "+2348012345678",
		},
		{
			name:        "Valid international phone number",
			country:     "NG",
			phone:       "+2348012345678",
			wantCountry: "NG",
			wantPhone:   "+2348012345678",
		},
		{
			name:        "Country code without plus",
			country:     "NG",
			phone:       "2348012345678",
			wantCountry: "NG",
			wantPhone:   "+2348012345678",
		},
		{
			name:        "Number without leading zero",
			country:     "NG",
			phone:       "8012345678",
			wantCountry: "NG",
			wantPhone:   "+2348012345678",
		},
		{
			name:        "Lowercase country and spaces",
			country:     " ng ",
			phone:       "0801 234 5678",
			wantCountry: "NG",
			wantPhone:   "+2348012345678",
		},
		{
			name:    "Missing country",
			country: "",
			phone:   "08012345678",
			wantErr: ErrCountryRequired,
		},
		{
			name:    "Missing phone number",
			country: "NG",
			phone:   "",
			wantErr: ErrPhoneRequired,
		},
		{
			name:    "Unsupported country",
			country: "US",
			phone:   "08012345678",
			wantErr: ErrUnsupportedCountry,
		},
		{
			name:    "Phone number too short",
			country: "NG",
			phone:   "080123",
			wantErr: ErrInvalidPhone,
		},
		{
			name:    "Phone number contains letters",
			country: "NG",
			phone:   "080ABC45678",
			wantErr: ErrInvalidPhone,
		},
		{
			name:    "Wrong international country code",
			country: "NG",
			phone:   "+12025550123",
			wantErr: ErrInvalidPhone,
		},
		{
			name:    "Invalid mobile prefix",
			country: "NG",
			phone:   "01234567890",
			wantErr: ErrInvalidPhone,
		},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			country, phone, err := ValidateProfile(
				tt.country,
				tt.phone,
			)

			if tt.wantErr != nil {

				if !errors.Is(err, tt.wantErr) {
					t.Fatalf(
						"Expected error %v, got %v",
						tt.wantErr,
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

			if country != tt.wantCountry {
				t.Errorf(
					"Expected country %q, got %q",
					tt.wantCountry,
					country,
				)
			}

			if phone != tt.wantPhone {
				t.Errorf(
					"Expected phone %q, got %q",
					tt.wantPhone,
					phone,
				)
			}
		})
	}
}

func TestIsProfileComplete(t *testing.T) {

	country := "NG"
	phone := "+2348012345678"
	invalidPhone := "123"

	if isProfileComplete(nil, nil) {
		t.Error("Empty profile should be incomplete")
	}

	if isProfileComplete(&country, nil) {
		t.Error("Profile without phone should be incomplete")
	}

	if isProfileComplete(&country, &invalidPhone) {
		t.Error("Profile with invalid phone should be incomplete")
	}

	if !isProfileComplete(&country, &phone) {
		t.Error("Valid profile should be complete")
	}
}
