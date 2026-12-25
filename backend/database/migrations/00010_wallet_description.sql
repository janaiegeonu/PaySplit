-- +goose Up
-- Wallets already exist; add the missing optional PRD metadata only.
ALTER TABLE wallets ADD COLUMN description TEXT NOT NULL DEFAULT ''
    CHECK (char_length(description) <= 500);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM wallets WHERE description <> '') THEN
        RAISE EXCEPTION 'Refusing to discard saved wallet descriptions';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE wallets DROP COLUMN description;
