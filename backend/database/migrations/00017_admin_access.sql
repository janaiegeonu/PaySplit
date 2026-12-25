-- +goose Up
CREATE TABLE admin_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(254) NOT NULL CHECK (email = lower(btrim(email)) AND length(email)>0),
    first_name VARCHAR(80) NOT NULL CHECK (length(btrim(first_name))>0),
    last_name VARCHAR(80) NOT NULL CHECK (length(btrim(last_name))>0),
    password_hash TEXT NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled')),
    role VARCHAR(20) NOT NULL DEFAULT 'observer' CHECK(role='observer'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX admin_accounts_email_idx ON admin_accounts(email);
CREATE TABLE admin_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id UUID NOT NULL REFERENCES admin_accounts(id) ON DELETE RESTRICT,
    token_hash CHAR(64) NOT NULL UNIQUE CHECK(token_hash ~ '^[a-f0-9]{64}$'),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK(expires_at>created_at)
);
CREATE INDEX admin_sessions_owner_idx ON admin_sessions(admin_id,expires_at) WHERE revoked_at IS NULL;
-- +goose Down
DROP TABLE admin_sessions;
DROP TABLE admin_accounts;
