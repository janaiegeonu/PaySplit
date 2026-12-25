-- +goose Up
-- Run with API stopped. Preserve all existing ledger accounts and entries.
LOCK TABLE wallets IN SHARE ROW EXCLUSIVE MODE;
LOCK TABLE ledger_accounts IN SHARE ROW EXCLUSIVE MODE;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM ledger_accounts
        WHERE account_role = 'wallet_balance' AND currency_code <> 'NGN'
    ) THEN
        RAISE EXCEPTION 'Non-NGN wallet ledger account requires reconciliation';
    END IF;
END;
$$;
-- +goose StatementEnd

INSERT INTO ledger_accounts (
    account_code, account_name, account_role, account_type, normal_side,
    user_id, wallet_id, currency_code
)
SELECT 'wallet_balance:' || id::text, name || ' Balance',
       'wallet_balance', 'liability', 'credit', user_id, id, 'NGN'
FROM wallets
ON CONFLICT (wallet_id) WHERE account_role = 'wallet_balance' DO NOTHING;

-- +goose StatementBegin
CREATE FUNCTION ensure_wallet_ledger_account_on_insert()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO ledger_accounts (
        account_code, account_name, account_role, account_type, normal_side,
        user_id, wallet_id, currency_code
    ) VALUES (
        'wallet_balance:' || NEW.id::text, NEW.name || ' Balance',
        'wallet_balance', 'liability', 'credit', NEW.user_id, NEW.id, 'NGN'
    );
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER wallet_ledger_account_on_insert
AFTER INSERT ON wallets
FOR EACH ROW EXECUTE FUNCTION ensure_wallet_ledger_account_on_insert();

-- +goose Down
-- Never delete accounting accounts or history on rollback.
DROP TRIGGER wallet_ledger_account_on_insert ON wallets;
DROP FUNCTION ensure_wallet_ledger_account_on_insert();
