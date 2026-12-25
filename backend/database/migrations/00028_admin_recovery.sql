-- +goose Up
CREATE TABLE admin_recovery_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id uuid NOT NULL REFERENCES admin_accounts(id) ON DELETE RESTRICT,
    token_hash char(64) NOT NULL UNIQUE CHECK(token_hash ~ '^[a-f0-9]{64}$'),
    credential_fingerprint char(64) NOT NULL CHECK(credential_fingerprint ~ '^[a-f0-9]{64}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    CHECK(expires_at > created_at)
);
CREATE INDEX admin_recovery_owner_idx ON admin_recovery_tokens(admin_id,created_at DESC);
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM admin_recovery_tokens) THEN
  RAISE EXCEPTION 'Recovery history exists; refuse destructive downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE admin_recovery_tokens;
