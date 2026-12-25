-- +goose Up

ALTER TABLE kyc_attempts
DROP CONSTRAINT kyc_attempts_status_check;

ALTER TABLE kyc_attempts
ADD CONSTRAINT kyc_attempts_status_check
CHECK (
    status IN (
        'creating',
        'creation_unknown',
        'pending',
        'completed',
        'expired',
        'creation_failed',
        'abandoned'
    )
);

-- Abandoning an attempt is currently permitted
-- only for known sandbox provider sessions.
ALTER TABLE kyc_attempts
ADD CONSTRAINT kyc_sandbox_abandoned_check
CHECK (
    status <> 'abandoned'
    OR (
        environment = 'test'
        AND provider_request_id IS NOT NULL
        AND hosted_url_ciphertext IS NULL
    )
);


-- +goose Down

ALTER TABLE kyc_attempts
DROP CONSTRAINT kyc_sandbox_abandoned_check;

ALTER TABLE kyc_attempts
DROP CONSTRAINT kyc_attempts_status_check;

ALTER TABLE kyc_attempts
ADD CONSTRAINT kyc_attempts_status_check
CHECK (
    status IN (
        'creating',
        'creation_unknown',
        'pending',
        'completed',
        'expired',
        'creation_failed'
    )
);