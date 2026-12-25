-- +goose Up
ALTER TABLE admin_accounts ADD COLUMN phone_number VARCHAR(16) CHECK (phone_number IS NULL OR phone_number ~ '^\+[1-9][0-9]{7,14}$');
CREATE TABLE account_closure_requests (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 user_id UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE RESTRICT,
 requested_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 status VARCHAR(20) NOT NULL DEFAULT 'pending_review' CHECK(status='pending_review')
);
-- Requests are review records only: they do not change account status or funds.
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM account_closure_requests) OR EXISTS(SELECT 1 FROM admin_accounts WHERE phone_number IS NOT NULL) THEN
   RAISE EXCEPTION 'Account review/profile records exist; refuse destructive downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE account_closure_requests;
ALTER TABLE admin_accounts DROP COLUMN phone_number;
