-- +goose Up
ALTER TABLE beneficiaries
    ADD COLUMN payment_narration VARCHAR(140) NOT NULL DEFAULT '',
    ADD COLUMN lookup_provider VARCHAR(30) NOT NULL DEFAULT 'unverified',
    ADD COLUMN lookup_environment VARCHAR(20) NOT NULL DEFAULT 'unknown',
    ADD COLUMN account_resolved_at TIMESTAMPTZ,
    ADD CONSTRAINT beneficiary_lookup_evidence_check CHECK (
       (lookup_provider = 'unverified' AND lookup_environment = 'unknown' AND account_resolved_at IS NULL)
       OR (lookup_provider = 'paystack' AND lookup_environment = 'test' AND account_resolved_at IS NOT NULL)
    );
-- +goose Down
ALTER TABLE beneficiaries DROP CONSTRAINT beneficiary_lookup_evidence_check,
 DROP COLUMN account_resolved_at, DROP COLUMN lookup_environment,
 DROP COLUMN lookup_provider, DROP COLUMN payment_narration;
