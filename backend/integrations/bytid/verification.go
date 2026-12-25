package bytid

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

var (
	ErrInvalidVerificationInput = errors.New(
		"invalid Bytid verification input",
	)

	ErrInvalidProviderResponse = errors.New(
		"invalid Bytid verification response",
	)
)

var referencePattern = regexp.MustCompile(
	`^[A-Za-z0-9._:-]{1,100}$`,
)

// CreateVerification creates a hosted verification
// session for the selected identity method.
func (c *Client) CreateVerification(
	ctx context.Context,
	input CreateVerificationInput,
) (*VerificationRequest, error) {

	input.Reference = strings.TrimSpace(
		input.Reference,
	)

	if !referencePattern.MatchString(
		input.Reference,
	) {
		return nil, ErrInvalidVerificationInput
	}

	// PaySplit requires the user to select
	// either BVN or NIN, not both.
	if len(input.IDTypes) != 1 {
		return nil, ErrInvalidVerificationInput
	}

	identityType := strings.ToLower(
		strings.TrimSpace(input.IDTypes[0]),
	)

	switch identityType {

	case "bvn", "nin":
		input.IDTypes = []string{identityType}

	default:
		return nil, ErrInvalidVerificationInput
	}

	if input.RedirectURL != "" {

		redirect, err := url.Parse(
			input.RedirectURL,
		)

		if err != nil ||
			redirect.Scheme != "https" ||
			redirect.Hostname() == "" ||
			redirect.User != nil {

			return nil, ErrInvalidVerificationInput
		}
	}

	var result VerificationRequest

	err := c.do(
		ctx,
		http.MethodPost,
		"/kyc/requests",
		input,
		&result,
	)

	if err != nil {
		return nil, err
	}

	if err := c.validateVerification(
		&result,
	); err != nil {

		return nil, err
	}

	if result.Reference != input.Reference {
		return nil, ErrInvalidProviderResponse
	}

	if len(result.IDTypes) != 1 ||
		result.IDTypes[0] != identityType {

		return nil, ErrInvalidProviderResponse
	}

	if result.Status != "pending" {
		return nil, ErrInvalidProviderResponse
	}

	// A newly created session must provide
	// a secure hosted verification URL.
	hostedURL, err := url.Parse(result.URL)

	if err != nil ||
		hostedURL.Scheme != "https" ||
		hostedURL.Hostname() == "" ||
		hostedURL.User != nil {

		return nil, ErrInvalidProviderResponse
	}

	return &result, nil
}

// GetVerification retrieves the authoritative provider
// status of an existing verification session.
func (c *Client) GetVerification(
	ctx context.Context,
	verificationID string,
) (*VerificationRequest, error) {

	id, err := uuid.Parse(
		strings.TrimSpace(verificationID),
	)

	if err != nil || id == uuid.Nil {
		return nil, ErrInvalidVerificationInput
	}

	var result VerificationRequest

	err = c.do(
		ctx,
		http.MethodGet,
		"/kyc/requests/"+id.String(),
		nil,
		&result,
	)

	if err != nil {
		return nil, err
	}

	if err := c.validateVerification(
		&result,
	); err != nil {

		return nil, err
	}

	returnedID, err := uuid.Parse(result.ID)

	if err != nil || returnedID != id {
		return nil, ErrInvalidProviderResponse
	}

	return &result, nil
}

// validateVerification checks the minimum expected
// properties of a provider response.
func (c *Client) validateVerification(
	result *VerificationRequest,
) error {

	if result == nil {
		return ErrInvalidProviderResponse
	}

	id, err := uuid.Parse(result.ID)

	if err != nil ||
		id == uuid.Nil ||
		result.Reference == "" ||
		result.Status == "" {

		return ErrInvalidProviderResponse
	}

	// A sandbox client must never accept
	// a result belonging to another environment.
	if result.Environment != c.environment {
		return ErrUnexpectedEnvironment
	}

	return nil
}
