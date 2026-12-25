-- +goose Up
-- Delivery claims are durable; an ambiguous SMTP result must never be blindly retried.
CREATE TABLE transactional_email_deliveries (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    event_key text NOT NULL CHECK (length(event_key) BETWEEN 1 AND 100),
    kind text NOT NULL CHECK (kind IN ('salary_received','wallet_receipt','allocation_alert')),
    state text NOT NULL CHECK (state IN ('sending','accepted','uncertain')),
    claimed_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    PRIMARY KEY (user_id, event_key),
    CHECK ((state='sending' AND finished_at IS NULL) OR (state<>'sending' AND finished_at IS NOT NULL))
);
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM transactional_email_deliveries) THEN
        RAISE EXCEPTION 'Delivery history exists; downgrade refused';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE transactional_email_deliveries;
