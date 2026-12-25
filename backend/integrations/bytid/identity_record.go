package bytid

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// VerifiedIdentityNames is intentionally limited to the two fields required
// for this phase. Raw ID numbers, photos, dates of birth and addresses are not retained.
type VerifiedIdentityNames struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// IdentityRecord is a separate provider record, not a hosted KYC session.
// Never serialize this object to a PaySplit HTTP response or log it.
type IdentityRecord struct {
	ID          string                 `json:"id"`
	Environment string                 `json:"environment"`
	Type        string                 `json:"type"`
	Status      string                 `json:"status"`
	Names       *VerifiedIdentityNames `json:"data"`
}

// GetIdentityRecord retrieves the identity linked by a trusted hosted result.
// It performs a read-only request; it does not create another identity check.
func (c *Client) GetIdentityRecord(ctx context.Context, verificationID string) (*IdentityRecord, error) {
	if c == nil || c.environment != "test" {
		return nil, ErrInvalidConfiguration
	}
	id, err := uuid.Parse(strings.TrimSpace(verificationID))
	if err != nil || id == uuid.Nil {
		return nil, ErrInvalidVerificationInput
	}
	var result IdentityRecord
	if err := c.do(ctx, http.MethodGet, "/verifications/"+id.String(), nil, &result); err != nil {
		return nil, err
	}
	returned, err := uuid.Parse(result.ID)
	if err != nil || returned != id || (result.Type != "bvn" && result.Type != "nin") || result.Status != "verified" {
		return nil, ErrInvalidProviderResponse
	}
	if result.Environment != c.environment {
		return nil, ErrUnexpectedEnvironment
	}
	return &result, nil
}
