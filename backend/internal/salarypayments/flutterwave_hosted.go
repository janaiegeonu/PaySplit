package salarypayments

import (
	"context"
	"github.com/jackc/pgx/v5"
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

// Caller holds owner/account lock. The transaction must stay open until the
// receipt or durable admin intent is recorded, so the budget cannot race.
func CheckHostedReceiptBudget(ctx context.Context, tx pgx.Tx) error {
	var db string
	if e := tx.QueryRow(ctx, `SELECT current_database()`).Scan(&db); e != nil {
		return e
	}
	if db != "paysplit_assessment" {
		return ErrUnsafeEnvironment
	}
	if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(427531601434)`); e != nil {
		return e
	}
	var count int64
	if e := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM salary_payments WHERE provider='flutterwave' AND environment='sandbox')+(SELECT count(*) FROM flutterwave_payin_runs WHERE state<>'processed')`).Scan(&count); e != nil {
		return e
	}
	if count >= hostedReceiptLimit {
		return ErrUnsafeEnvironment
	}
	return nil
}
