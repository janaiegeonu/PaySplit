-- +goose Up
CREATE TABLE email_notification_preferences (
 user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 salary_received boolean NOT NULL DEFAULT false,
 wallet_receipts boolean NOT NULL DEFAULT false,
 allocation_alerts boolean NOT NULL DEFAULT false,
 monthly_summary boolean NOT NULL DEFAULT false,
 updated_at timestamptz NOT NULL DEFAULT now()
);
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM email_notification_preferences) THEN
  RAISE EXCEPTION 'Saved email preferences exist; downgrade refused';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE email_notification_preferences;
