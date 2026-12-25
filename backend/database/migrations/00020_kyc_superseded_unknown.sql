-- +goose Up
-- Distinguish a locally retired, uncertain sandbox request from a confirmed
-- provider failure. This state never grants eligibility or asserts an outcome.
ALTER TABLE kyc_attempts DROP CONSTRAINT kyc_attempts_status_check;
ALTER TABLE kyc_attempts ADD CONSTRAINT kyc_attempts_status_check CHECK (
    status IN ('creating', 'creation_unknown', 'pending', 'completed',
               'expired', 'creation_failed', 'abandoned', 'superseded_unknown')
);
ALTER TABLE kyc_attempts ADD CONSTRAINT kyc_superseded_unknown_check CHECK (
    status <> 'superseded_unknown' OR (
        environment = 'test' AND provider = 'bytid'
        AND provider_request_id IS NULL AND provider_status IS NULL
        AND provider_outcome IS NULL AND hosted_url_ciphertext IS NULL
        AND expires_at IS NULL AND completed_at IS NULL
        AND identity_status IS NULL AND face_match_status IS NULL
        AND liveness_status = 'not_started'
        AND account_match_status = 'not_checked'
        AND identity_verification_id IS NULL
        AND account_match_checked_at IS NULL
        AND account_match_identity_version IS NULL
    )
);

-- +goose Down
-- Refuse rollback while the distinct historical state is in use.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM kyc_attempts WHERE status = 'superseded_unknown') THEN
        RAISE EXCEPTION 'Cannot roll back: superseded sandbox attempt history exists';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE kyc_attempts DROP CONSTRAINT kyc_superseded_unknown_check;
ALTER TABLE kyc_attempts DROP CONSTRAINT kyc_attempts_status_check;
ALTER TABLE kyc_attempts ADD CONSTRAINT kyc_attempts_status_check CHECK (
    status IN ('creating', 'creation_unknown', 'pending', 'completed',
               'expired', 'creation_failed', 'abandoned')
);
