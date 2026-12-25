-- +goose Up
-- Bind matching evidence to the registered account names at comparison time.
ALTER TABLE users ADD COLUMN kyc_identity_version BIGINT NOT NULL DEFAULT 1
    CHECK (kyc_identity_version > 0);
ALTER TABLE kyc_attempts ADD COLUMN account_match_identity_version BIGINT
    CHECK (account_match_identity_version > 0);
ALTER TABLE kyc_attempts ADD CONSTRAINT kyc_match_version_requires_evidence
    CHECK (account_match_identity_version IS NULL OR account_match_status <> 'not_checked');

-- Old comparisons deliberately remain unbound. Re-run matching after migration.
-- No historical provider result is deleted or silently treated as current evidence.
-- +goose StatementBegin
CREATE FUNCTION kyc_bump_identity_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.first_name IS DISTINCT FROM OLD.first_name OR NEW.last_name IS DISTINCT FROM OLD.last_name THEN
        NEW.kyc_identity_version := OLD.kyc_identity_version + 1;
    ELSE
        NEW.kyc_identity_version := OLD.kyc_identity_version;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER kyc_identity_version_before_update
BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION kyc_bump_identity_version();

-- +goose StatementBegin
CREATE FUNCTION kyc_invalidate_approval_on_name_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kyc_identity_version IS DISTINCT FROM OLD.kyc_identity_version THEN
        UPDATE kyc_cases
        SET status = 'reverification_required', reviewed_at = NULL, updated_at = NOW()
        WHERE user_id = NEW.id AND status = 'approved';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER kyc_identity_approval_after_update
AFTER UPDATE ON users FOR EACH ROW EXECUTE FUNCTION kyc_invalidate_approval_on_name_change();

-- +goose Down
-- Rollback disables name-change invalidation: revoke sandbox approval first.
UPDATE kyc_cases SET status = 'reverification_required', reviewed_at = NULL, updated_at = NOW()
WHERE status = 'approved';
DROP TRIGGER kyc_identity_approval_after_update ON users;
DROP FUNCTION kyc_invalidate_approval_on_name_change();
DROP TRIGGER kyc_identity_version_before_update ON users;
DROP FUNCTION kyc_bump_identity_version();
ALTER TABLE kyc_attempts DROP CONSTRAINT kyc_match_version_requires_evidence;
ALTER TABLE kyc_attempts DROP COLUMN account_match_identity_version;
ALTER TABLE users DROP COLUMN kyc_identity_version;
