-- +goose Up
ALTER TABLE users ADD COLUMN google_subject VARCHAR(255);
ALTER TABLE users ADD CONSTRAINT users_google_subject_valid CHECK (google_subject IS NULL OR length(btrim(google_subject)) > 0);
CREATE UNIQUE INDEX users_google_subject_unique_idx ON users(google_subject) WHERE google_subject IS NOT NULL;

-- +goose Down
-- A downgrade must not silently orphan Google-created accounts. Remove the
-- association only through an explicitly designed recovery/migration procedure.
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM users WHERE google_subject IS NOT NULL) THEN
  RAISE EXCEPTION 'Google identities exist; refusing destructive downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX users_google_subject_unique_idx;
ALTER TABLE users DROP CONSTRAINT users_google_subject_valid;
ALTER TABLE users DROP COLUMN google_subject;
