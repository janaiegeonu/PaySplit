-- +goose Up
ALTER TABLE beneficiaries DROP CONSTRAINT beneficiary_lookup_evidence_check;
ALTER TABLE beneficiaries ADD CONSTRAINT beneficiary_lookup_evidence_check CHECK ((lookup_provider='unverified' AND lookup_environment='unknown' AND account_resolved_at IS NULL) OR (lookup_provider IN ('paystack','flutterwave') AND lookup_environment='test' AND account_resolved_at IS NOT NULL));
ALTER TABLE transactions DROP CONSTRAINT transactions_transaction_type_check;
ALTER TABLE transactions ADD CONSTRAINT transactions_transaction_type_check CHECK (transaction_type IN ('salary_credit','admin_test_payin','wallet_allocation','beneficiary_transfer','beneficiary_reservation','wallet_to_salary','fee','refund','reversal'));
CREATE TABLE flutterwave_payouts (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 allocation_id uuid NOT NULL UNIQUE REFERENCES split_allocations(id) ON DELETE RESTRICT,
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 transaction_id uuid NOT NULL UNIQUE REFERENCES transactions(id) ON DELETE RESTRICT,
 reservation_transaction_id uuid NOT NULL UNIQUE REFERENCES transactions(id) ON DELETE RESTRICT,
 salary_ledger_id uuid NOT NULL REFERENCES ledger_accounts(id) ON DELETE RESTRICT,
 payable_ledger_id uuid NOT NULL REFERENCES ledger_accounts(id) ON DELETE RESTRICT,
 bank_code varchar(10) NOT NULL CHECK(bank_code='044'),
 account_cipher bytea NOT NULL CHECK(octet_length(account_cipher)>0),
 reference varchar(160) NOT NULL UNIQUE,
 amount_kobo bigint NOT NULL CHECK(amount_kobo BETWEEN 1 AND 1000000000),
 fee_cap_kobo bigint NOT NULL CHECK(fee_cap_kobo BETWEEN 0 AND 100000),
 actual_fee_kobo bigint CHECK(actual_fee_kobo BETWEEN 0 AND fee_cap_kobo),
 provider_id bigint UNIQUE CHECK(provider_id>0),
 state varchar(20) NOT NULL DEFAULT 'queued' CHECK(state IN ('queued','submitting','submitted','uncertain','succeeded','failed')),
 retry_at timestamptz NOT NULL DEFAULT now(),
 created_at timestamptz NOT NULL DEFAULT now(),
 completed_at timestamptz,
 CHECK((state IN ('succeeded','failed'))=(completed_at IS NOT NULL)),
 CHECK(state NOT IN ('submitted','succeeded','failed') OR provider_id IS NOT NULL)
);
CREATE INDEX flutterwave_payout_work_idx ON flutterwave_payouts(retry_at,id) WHERE state IN ('queued','submitted');
ALTER TABLE transactional_email_deliveries DROP CONSTRAINT transactional_email_deliveries_kind_check;
ALTER TABLE transactional_email_deliveries ADD CONSTRAINT transactional_email_deliveries_kind_check CHECK (kind IN ('salary_received','wallet_receipt','beneficiary_receipt','allocation_alert','welcome','verification_result','monthly_summary'));
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'Financial payout migration is forward-only; retain evidence and use a corrective migration'; END $$;
-- +goose StatementEnd
