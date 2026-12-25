-- +goose Up
ALTER TABLE transactional_email_deliveries DROP CONSTRAINT transactional_email_deliveries_kind_check;
ALTER TABLE transactional_email_deliveries ADD CONSTRAINT transactional_email_deliveries_kind_check CHECK (kind IN ('salary_received','wallet_receipt','allocation_alert','welcome','verification_result','monthly_summary'));
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM transactional_email_deliveries WHERE kind IN ('welcome','verification_result','monthly_summary')) THEN
  RAISE EXCEPTION 'Lifecycle delivery history exists; downgrade refused';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE transactional_email_deliveries DROP CONSTRAINT transactional_email_deliveries_kind_check;
ALTER TABLE transactional_email_deliveries ADD CONSTRAINT transactional_email_deliveries_kind_check CHECK (kind IN ('salary_received','wallet_receipt','allocation_alert'));
