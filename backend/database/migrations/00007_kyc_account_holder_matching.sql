-- +goose Up
-- Record comparison results, not additional copies of identity data.
ALTER TABLE kyc_attempts
    ADD COLUMN identity_verification_id UUID,
    ADD COLUMN account_match_status VARCHAR(20) NOT NULL DEFAULT 'not_checked',
    ADD COLUMN account_match_checked_at TIMESTAMPTZ;

ALTER TABLE kyc_attempts ADD CONSTRAINT kyc_account_match_status_check
CHECK (account_match_status IN ('not_checked', 'matched', 'mismatch', 'unavailable'));

ALTER TABLE kyc_attempts ADD CONSTRAINT kyc_account_match_evidence_check
CHECK (
    (account_match_status = 'not_checked'
        AND identity_verification_id IS NULL
        AND account_match_checked_at IS NULL)
    OR
    (account_match_status <> 'not_checked'
        AND identity_verification_id IS NOT NULL
        AND account_match_checked_at IS NOT NULL
        AND environment = 'test'
        AND provider = 'bytid'
        AND status = 'completed'
        AND provider_status IS NOT DISTINCT FROM 'completed'
        AND provider_outcome IS NOT DISTINCT FROM 'verified'
        AND identity_status IS NOT DISTINCT FROM 'verified'
        AND face_match_status IS NOT DISTINCT FROM 'matched'
        AND liveness_status = 'passed')
);

-- Prevent attaching the same provider verification record to two attempts.
CREATE UNIQUE INDEX kyc_identity_verification_unique_idx
ON kyc_attempts (provider, environment, identity_verification_id)
WHERE identity_verification_id IS NOT NULL;

-- +goose Down
-- This removes account-matching evidence; do not roll back casually.
DROP INDEX kyc_identity_verification_unique_idx;
ALTER TABLE kyc_attempts DROP CONSTRAINT kyc_account_match_evidence_check;
ALTER TABLE kyc_attempts DROP CONSTRAINT kyc_account_match_status_check;
ALTER TABLE kyc_attempts DROP COLUMN account_match_checked_at,
    DROP COLUMN account_match_status, DROP COLUMN identity_verification_id;
