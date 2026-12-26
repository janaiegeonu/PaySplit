package salarypayments

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
	"strings"
)

// Dedicated assessment DB only. The Flutterwave client accepts V3 test keys only.
// The local flow constructor and local admin/manual guards remain unchanged.
func NewHostedFlutterwaveFlow(pool *pgxpool.Pool, c *flutterwavesandbox.Client, enc *security.Encryptor, secret, env string, payoutEnc *security.Encryptor, payoutCap int64) (*FlutterwaveFlow, error) {
	if !hostedassessment.Allowed(pool, env) || c == nil || enc == nil || len(secret) < 32 || strings.ContainsAny(secret, " \t\r\n") || payoutCap < 0 || payoutCap > 100000 || (payoutCap > 0 && payoutEnc == nil) {
		return nil, ErrUnsafeEnvironment
	}
	f := &FlutterwaveFlow{Pool: pool, Client: c, Enc: enc, Secret: secret, AllowIncoming: true, hostedAssessment: true}
	if payoutCap > 0 {
		f.PayoutEnc = payoutEnc
		f.PayoutCap = payoutCap
	}
	return f, nil
}

const hostedReceiptLimit int64 = 50
const hostedReceiptMaxKobo int64 = 50000000
