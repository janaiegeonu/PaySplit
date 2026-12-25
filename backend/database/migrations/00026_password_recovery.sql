-- +goose Up
CREATE TABLE password_recovery_requests (
    token_hash text PRIMARY KEY CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    user_id uuid NOT NULL REFERENCES users(id),
    credential_fingerprint text NOT NULL CHECK (credential_fingerprint ~ '^[0-9a-f]{64}$'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    CHECK (expires_at > created_at)
);
CREATE INDEX password_recovery_user_created_idx ON password_recovery_requests(user_id, created_at DESC);
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM password_recovery_requests) THEN
        RAISE EXCEPTION 'Recovery history exists; refusing destructive downgrade';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE password_recovery_requests;
