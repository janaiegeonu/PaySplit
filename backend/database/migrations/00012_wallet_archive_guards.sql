-- +goose Up
-- Conservative v1: archive only never-funded wallets with no recorded activity.
-- Writers lock the destination wallet, preventing races with archive.
-- +goose StatementBegin
CREATE FUNCTION guard_unused_wallet_archive() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'archived' AND NEW.status <> OLD.status THEN
        RAISE EXCEPTION 'Archived wallet cannot be reopened' USING ERRCODE='23514', CONSTRAINT='wallet_archive_safe';
    END IF;
    IF OLD.status = 'active' AND NEW.status = 'archived' THEN
        IF NOT EXISTS (SELECT 1 FROM ledger_accounts a WHERE a.wallet_id=OLD.id AND a.user_id=OLD.user_id AND a.account_role='wallet_balance' AND a.account_type='liability' AND a.normal_side='credit' AND a.currency_code='NGN' AND a.status='active')
        OR EXISTS (SELECT 1 FROM ledger_accounts a JOIN ledger_entries e ON e.ledger_account_id=a.id WHERE a.wallet_id=OLD.id)
        OR EXISTS (SELECT 1 FROM split_rules r WHERE r.wallet_id=OLD.id AND r.status<>'deleted')
        OR EXISTS (SELECT 1 FROM split_allocations x WHERE x.destination_type_snapshot='wallet' AND x.destination_id_snapshot=OLD.id)
        OR EXISTS (SELECT 1 FROM transactions t WHERE t.user_id=OLD.user_id AND t.status IN ('pending','processing','requires_reconciliation') AND t.transaction_type IN ('wallet_allocation','wallet_to_salary','refund','reversal')) THEN
            RAISE EXCEPTION 'Wallet archive requires unused wallet and resolved activity' USING ERRCODE='23514', CONSTRAINT='wallet_archive_safe';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER wallet_archive_safe_before_update BEFORE UPDATE OF status ON wallets FOR EACH ROW EXECUTE FUNCTION guard_unused_wallet_archive();

-- +goose StatementBegin
CREATE FUNCTION require_active_wallet_destination(wallet uuid, owner uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE current_status text;
BEGIN
    SELECT status INTO current_status FROM wallets WHERE id=wallet AND user_id=owner FOR UPDATE;
    IF current_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'Wallet destination is unavailable' USING ERRCODE='23514', CONSTRAINT='wallet_destination_active';
    END IF;
END;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION guard_wallet_rule_destination() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.wallet_id IS NOT NULL AND NEW.status <> 'deleted' THEN
        PERFORM require_active_wallet_destination(NEW.wallet_id, NEW.user_id);
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER wallet_rule_destination_guard BEFORE INSERT OR UPDATE ON split_rules FOR EACH ROW EXECUTE FUNCTION guard_wallet_rule_destination();
-- +goose StatementBegin
CREATE FUNCTION guard_wallet_allocation_destination() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.destination_type_snapshot='wallet' THEN
        PERFORM require_active_wallet_destination(NEW.destination_id_snapshot, NEW.user_id);
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER wallet_allocation_destination_guard BEFORE INSERT OR UPDATE ON split_allocations FOR EACH ROW EXECUTE FUNCTION guard_wallet_allocation_destination();
-- +goose StatementBegin
CREATE FUNCTION guard_wallet_entry_destination() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE wallet uuid; owner uuid; journal_owner uuid;
BEGIN
    SELECT wallet_id,user_id INTO wallet,owner FROM ledger_accounts WHERE id=NEW.ledger_account_id AND account_role='wallet_balance';
    IF wallet IS NOT NULL THEN
        SELECT user_id INTO journal_owner FROM ledger_journals WHERE id=NEW.journal_id;
        IF journal_owner IS DISTINCT FROM owner THEN
            RAISE EXCEPTION 'Wallet journal owner mismatch' USING ERRCODE='23514', CONSTRAINT='wallet_journal_owner';
        END IF;
        PERFORM require_active_wallet_destination(wallet,owner);
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER wallet_entry_destination_guard BEFORE INSERT OR UPDATE ON ledger_entries FOR EACH ROW EXECUTE FUNCTION guard_wallet_entry_destination();

-- +goose Down
DROP TRIGGER wallet_entry_destination_guard ON ledger_entries;
DROP FUNCTION guard_wallet_entry_destination();
DROP TRIGGER wallet_allocation_destination_guard ON split_allocations;
DROP FUNCTION guard_wallet_allocation_destination();
DROP TRIGGER wallet_rule_destination_guard ON split_rules;
DROP FUNCTION guard_wallet_rule_destination();
DROP FUNCTION require_active_wallet_destination(uuid,uuid);
DROP TRIGGER wallet_archive_safe_before_update ON wallets;
DROP FUNCTION guard_unused_wallet_archive();
