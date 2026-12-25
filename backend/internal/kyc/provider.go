package kyc

import (
	"context"

	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
)

// HostedProvider defines the hosted verification operations
// required by the KYC service.
type HostedProvider interface {
	CreateVerification(
		ctx context.Context,
		input bytid.CreateVerificationInput,
	) (*bytid.VerificationRequest, error)

	GetVerification(
		ctx context.Context,
		verificationID string,
	) (*bytid.VerificationRequest, error)
}
