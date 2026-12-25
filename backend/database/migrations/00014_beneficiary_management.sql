-- +goose Up
CREATE INDEX beneficiary_allocation_activity_idx ON split_allocations(user_id,destination_id_snapshot,created_at DESC,id DESC) WHERE destination_type_snapshot='beneficiary';
-- +goose StatementBegin
CREATE FUNCTION guard_beneficiary_management() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status='archived' AND NEW IS DISTINCT FROM OLD THEN
        RAISE EXCEPTION 'Archived beneficiary cannot be changed' USING ERRCODE='23514', CONSTRAINT='beneficiary_archive_safe';
    END IF;
    IF ROW(NEW.id,NEW.user_id,NEW.account_name,NEW.bank_name,NEW.bank_code,NEW.account_number_ciphertext,NEW.account_number_last4,NEW.lookup_provider,NEW.lookup_environment,NEW.account_resolved_at) IS DISTINCT FROM ROW(OLD.id,OLD.user_id,OLD.account_name,OLD.bank_name,OLD.bank_code,OLD.account_number_ciphertext,OLD.account_number_last4,OLD.lookup_provider,OLD.lookup_environment,OLD.account_resolved_at) THEN
        RAISE EXCEPTION 'Create a new confirmed beneficiary to change account details' USING ERRCODE='23514', CONSTRAINT='beneficiary_identity_immutable';
    END IF;
    IF OLD.status='active' AND NEW.status='archived' THEN
        IF EXISTS(SELECT 1 FROM split_rules WHERE beneficiary_id=OLD.id AND status<>'deleted')
        OR EXISTS(SELECT 1 FROM split_allocations WHERE destination_type_snapshot='beneficiary' AND destination_id_snapshot=OLD.id)
        OR EXISTS(SELECT 1 FROM transactions WHERE user_id=OLD.user_id AND status IN ('pending','processing','requires_reconciliation') AND transaction_type IN ('beneficiary_transfer','refund','reversal')) THEN
            RAISE EXCEPTION 'Beneficiary archive requires unused recipient and resolved activity' USING ERRCODE='23514', CONSTRAINT='beneficiary_archive_safe';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER beneficiary_management_guard BEFORE UPDATE ON beneficiaries FOR EACH ROW EXECUTE FUNCTION guard_beneficiary_management();
-- +goose StatementBegin
CREATE FUNCTION require_active_beneficiary_destination(dest uuid, owner uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE current_status text;
BEGIN
    SELECT status INTO current_status FROM beneficiaries WHERE id=dest AND user_id=owner FOR UPDATE;
    IF current_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'Beneficiary destination unavailable' USING ERRCODE='23514', CONSTRAINT='beneficiary_destination_active';
    END IF;
END;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION guard_beneficiary_rule_destination() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.beneficiary_id IS NOT NULL AND NEW.status<>'deleted' THEN
        PERFORM require_active_beneficiary_destination(NEW.beneficiary_id,NEW.user_id);
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER beneficiary_rule_destination_guard BEFORE INSERT OR UPDATE ON split_rules FOR EACH ROW EXECUTE FUNCTION guard_beneficiary_rule_destination();
-- +goose StatementBegin
CREATE FUNCTION guard_beneficiary_allocation_destination() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.destination_type_snapshot='beneficiary' THEN
        PERFORM require_active_beneficiary_destination(NEW.destination_id_snapshot,NEW.user_id);
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER beneficiary_allocation_destination_guard BEFORE INSERT OR UPDATE ON split_allocations FOR EACH ROW EXECUTE FUNCTION guard_beneficiary_allocation_destination();
-- +goose Down
DROP TRIGGER beneficiary_allocation_destination_guard ON split_allocations;
DROP FUNCTION guard_beneficiary_allocation_destination();
DROP TRIGGER beneficiary_rule_destination_guard ON split_rules;
DROP FUNCTION guard_beneficiary_rule_destination();
DROP FUNCTION require_active_beneficiary_destination(uuid,uuid);
DROP TRIGGER beneficiary_management_guard ON beneficiaries;
DROP FUNCTION guard_beneficiary_management();
DROP INDEX beneficiary_allocation_activity_idx;
