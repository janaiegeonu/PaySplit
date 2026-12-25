-- +goose Up
-- Existing provider records remain unclassified until explicitly reconciled.
ALTER TABLE salary_accounts ADD COLUMN environment VARCHAR(10)
    CHECK (environment IN ('test', 'live'));

ALTER TABLE salary_accounts ADD CONSTRAINT salary_account_local_sandbox_check
    CHECK (provider <> 'local_sandbox' OR (
        environment IS NOT DISTINCT FROM 'test'
        AND bank_code IS NOT DISTINCT FROM 'SIMULATOR'
    ));

-- Synthetic account numbers, not bank-issued numbers. Never reset or cycle.
CREATE SEQUENCE salary_account_simulator_number_seq
    AS BIGINT MINVALUE 1 MAXVALUE 9999999 NO CYCLE;

-- +goose Down
-- Do not roll back after simulator accounts have been issued: restarting
-- the sequence would otherwise reuse synthetic account identifiers.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM salary_accounts WHERE provider = 'local_sandbox') THEN
        RAISE EXCEPTION 'Cannot roll back while local sandbox accounts exist';
    END IF;
END $$;
-- +goose StatementEnd
DROP SEQUENCE salary_account_simulator_number_seq;
ALTER TABLE salary_accounts DROP CONSTRAINT salary_account_local_sandbox_check;
ALTER TABLE salary_accounts DROP COLUMN environment;
