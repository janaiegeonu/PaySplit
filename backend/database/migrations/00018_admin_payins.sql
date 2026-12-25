-- +goose Up
ALTER TABLE admin_accounts ADD COLUMN can_initiate_payins BOOLEAN NOT NULL DEFAULT false;
CREATE TABLE admin_payin_runs (
    id UUID PRIMARY KEY,
    admin_id UUID NOT NULL REFERENCES admin_accounts(id) ON DELETE RESTRICT,
    request_id UUID NOT NULL,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    amount_kobo BIGINT NOT NULL CHECK(amount_kobo BETWEEN 1 AND 1000000000),
    review_hash CHAR(64) NOT NULL CHECK(review_hash ~ '^[0-9a-f]{64}$'),
    reference VARCHAR(80) NOT NULL UNIQUE CHECK(reference='sim-admin-'||id::text),
    salary_payment_id UUID NOT NULL UNIQUE,
    split_execution_id UUID NOT NULL UNIQUE,
    result JSONB NOT NULL CHECK(jsonb_typeof(result)='object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(admin_id,request_id),
    FOREIGN KEY(salary_payment_id,user_id) REFERENCES salary_payments(id,user_id) ON DELETE RESTRICT,
    FOREIGN KEY(split_execution_id,user_id) REFERENCES split_executions(id,user_id) ON DELETE RESTRICT
);
CREATE INDEX admin_payin_runs_created_idx ON admin_payin_runs(created_at DESC,id DESC);
-- +goose Down
-- Financial run history must not be dropped in a populated database.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS(SELECT 1 FROM admin_payin_runs) THEN
        RAISE EXCEPTION 'admin pay-in history exists; refuse destructive rollback';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE admin_payin_runs;
ALTER TABLE admin_accounts DROP COLUMN can_initiate_payins;
