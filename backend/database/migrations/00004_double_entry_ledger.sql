-- +goose Up

-- ==========================================
-- 1. LEDGER ACCOUNTS
-- ==========================================

CREATE TABLE ledger_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    account_code VARCHAR(120) NOT NULL UNIQUE,

    account_name VARCHAR(120) NOT NULL,

    account_role VARCHAR(40) NOT NULL
        CHECK (
            account_role IN (
                'provider_cash',
                'salary_balance',
                'wallet_balance',
                'beneficiary_payable',
                'platform_fee_revenue',
                'provider_fee_expense'
            )
        ),

    account_type VARCHAR(20) NOT NULL
        CHECK (
            account_type IN (
                'asset',
                'liability',
                'income',
                'expense'
            )
        ),

    normal_side VARCHAR(10) NOT NULL
        CHECK (normal_side IN ('debit', 'credit')),

    user_id UUID REFERENCES users(id) ON DELETE RESTRICT,

    salary_account_id UUID,

    wallet_id UUID,

    provider VARCHAR(80),

    provider_environment VARCHAR(20)
        CHECK (
            provider_environment IS NULL
            OR provider_environment IN ('sandbox', 'live')
        ),

    currency_code CHAR(3) NOT NULL DEFAULT 'NGN'
        CHECK (currency_code ~ '^[A-Z]{3}$'),

    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'frozen', 'closed')),

    description TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (id, currency_code),

    -- Assets and expenses normally increase on debit.
    -- Liabilities and income normally increase on credit.
    CHECK (
        (
            account_type IN ('asset', 'expense')
            AND normal_side = 'debit'
        )
        OR
        (
            account_type IN ('liability', 'income')
            AND normal_side = 'credit'
        )
    ),

    -- Ensure the account role matches its ownership
    -- and accounting classification.
    CHECK (
        (
            account_role = 'provider_cash'
            AND account_type = 'asset'
            AND user_id IS NULL
            AND salary_account_id IS NULL
            AND wallet_id IS NULL
            AND provider IS NOT NULL
            AND provider_environment IS NOT NULL
        )
        OR
        (
            account_role = 'salary_balance'
            AND account_type = 'liability'
            AND user_id IS NOT NULL
            AND salary_account_id IS NOT NULL
            AND wallet_id IS NULL
            AND provider IS NULL
            AND provider_environment IS NULL
        )
        OR
        (
            account_role = 'wallet_balance'
            AND account_type = 'liability'
            AND user_id IS NOT NULL
            AND salary_account_id IS NULL
            AND wallet_id IS NOT NULL
            AND provider IS NULL
            AND provider_environment IS NULL
        )
        OR
        (
            account_role = 'beneficiary_payable'
            AND account_type = 'liability'
            AND user_id IS NOT NULL
            AND salary_account_id IS NULL
            AND wallet_id IS NULL
            AND provider IS NULL
            AND provider_environment IS NULL
        )
        OR
        (
            account_role = 'platform_fee_revenue'
            AND account_type = 'income'
            AND user_id IS NULL
            AND salary_account_id IS NULL
            AND wallet_id IS NULL
            AND provider IS NULL
            AND provider_environment IS NULL
        )
        OR
        (
            account_role = 'provider_fee_expense'
            AND account_type = 'expense'
            AND user_id IS NULL
            AND salary_account_id IS NULL
            AND wallet_id IS NULL
            AND provider IS NOT NULL
            AND provider_environment IS NOT NULL
        )
    ),

    FOREIGN KEY (salary_account_id, user_id)
        REFERENCES salary_accounts(id, user_id)
        ON DELETE RESTRICT,

    FOREIGN KEY (wallet_id, user_id)
        REFERENCES wallets(id, user_id)
        ON DELETE RESTRICT
);

-- One ledger balance account per salary account.
CREATE UNIQUE INDEX ledger_salary_balance_unique_idx
ON ledger_accounts(salary_account_id)
WHERE account_role = 'salary_balance';

-- One ledger balance account per Wallet.
CREATE UNIQUE INDEX ledger_wallet_balance_unique_idx
ON ledger_accounts(wallet_id)
WHERE account_role = 'wallet_balance';

-- One Beneficiary payable account per user and currency.
CREATE UNIQUE INDEX ledger_beneficiary_payable_unique_idx
ON ledger_accounts(user_id, currency_code)
WHERE account_role = 'beneficiary_payable';

-- One provider cash account per provider environment and currency.
CREATE UNIQUE INDEX ledger_provider_cash_unique_idx
ON ledger_accounts(provider, provider_environment, currency_code)
WHERE account_role = 'provider_cash';

CREATE UNIQUE INDEX ledger_platform_fee_unique_idx
ON ledger_accounts(currency_code)
WHERE account_role = 'platform_fee_revenue';

CREATE INDEX ledger_accounts_user_idx
ON ledger_accounts(user_id, account_role);


-- ==========================================
-- 2. LEDGER JOURNALS
-- ==========================================

CREATE TABLE ledger_journals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    transaction_id UUID NOT NULL UNIQUE,

    journal_reference VARCHAR(100) NOT NULL UNIQUE,

    journal_type VARCHAR(40) NOT NULL
        CHECK (
            journal_type IN (
                'salary_receipt',
                'wallet_allocation',
                'beneficiary_reservation',
                'beneficiary_settlement',
                'wallet_to_salary',
                'fee',
                'refund',
                'reversal',
                'adjustment'
            )
        ),

    status VARCHAR(20) NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'posted')),

    currency_code CHAR(3) NOT NULL DEFAULT 'NGN'
        CHECK (currency_code ~ '^[A-Z]{3}$'),

    description TEXT,

    reversal_of_journal_id UUID,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    posted_at TIMESTAMPTZ,

    UNIQUE (id, user_id),

    UNIQUE (id, currency_code),

    FOREIGN KEY (transaction_id, user_id)
        REFERENCES transactions(id, user_id)
        ON DELETE RESTRICT,

    FOREIGN KEY (reversal_of_journal_id, user_id)
        REFERENCES ledger_journals(id, user_id)
        ON DELETE RESTRICT,

    CHECK (
        (status = 'posted') = (posted_at IS NOT NULL)
    ),

    CHECK (
        (journal_type = 'reversal')
        =
        (reversal_of_journal_id IS NOT NULL)
    )
);

CREATE INDEX ledger_journals_user_date_idx
ON ledger_journals(user_id, created_at DESC);


-- ==========================================
-- 3. LEDGER ENTRIES
-- ==========================================

CREATE TABLE ledger_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    journal_id UUID NOT NULL,

    ledger_account_id UUID NOT NULL,

    entry_sequence SMALLINT NOT NULL
        CHECK (entry_sequence > 0),

    entry_side VARCHAR(10) NOT NULL
        CHECK (entry_side IN ('debit', 'credit')),

    amount_kobo BIGINT NOT NULL
        CHECK (amount_kobo > 0),

    currency_code CHAR(3) NOT NULL DEFAULT 'NGN',

    memo TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    FOREIGN KEY (journal_id, currency_code)
        REFERENCES ledger_journals(id, currency_code)
        ON DELETE RESTRICT,

    FOREIGN KEY (ledger_account_id, currency_code)
        REFERENCES ledger_accounts(id, currency_code)
        ON DELETE RESTRICT,

    UNIQUE (journal_id, entry_sequence)
);

CREATE INDEX ledger_entries_account_idx
ON ledger_entries(ledger_account_id, created_at DESC);

CREATE INDEX ledger_entries_journal_idx
ON ledger_entries(journal_id);


-- ==========================================
-- 4. VERIFY JOURNAL BALANCE BEFORE POSTING
-- ==========================================

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enforce_posted_ledger_journal_balance()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    entry_count BIGINT;
    total_debits NUMERIC;
    total_credits NUMERIC;
BEGIN
    IF NEW.status <> 'posted' THEN
        RETURN NULL;
    END IF;

    SELECT
        COUNT(*),
        COALESCE(
            SUM(amount_kobo) FILTER (WHERE entry_side = 'debit'),
            0
        ),
        COALESCE(
            SUM(amount_kobo) FILTER (WHERE entry_side = 'credit'),
            0
        )
    INTO
        entry_count,
        total_debits,
        total_credits
    FROM ledger_entries
    WHERE journal_id = NEW.id;

    IF entry_count < 2 THEN
        RAISE EXCEPTION
            'Ledger journal % must contain at least two entries',
            NEW.journal_reference
            USING ERRCODE = '23514';
    END IF;

    IF total_debits <= 0
       OR total_credits <= 0
       OR total_debits <> total_credits THEN

        RAISE EXCEPTION
            'Unbalanced journal %. Debits: %, Credits: %',
            NEW.journal_reference,
            total_debits,
            total_credits
            USING ERRCODE = '23514';
    END IF;

    RETURN NULL;
END;
$$;
-- +goose StatementEnd


-- ==========================================
-- 5. PROTECT POSTED LEDGER ENTRIES
-- ==========================================

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION guard_ledger_entry_changes()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    journal_status VARCHAR(20);
    journal_user_id UUID;
    account_user_id UUID;
BEGIN
    IF TG_OP IN ('UPDATE', 'DELETE') THEN

        SELECT status
        INTO journal_status
        FROM ledger_journals
        WHERE id = OLD.journal_id;

        IF journal_status = 'posted' THEN
            RAISE EXCEPTION
                'Entries belonging to a posted journal are immutable';
        END IF;

    END IF;

    IF TG_OP IN ('INSERT', 'UPDATE') THEN

        SELECT status, user_id
        INTO journal_status, journal_user_id
        FROM ledger_journals
        WHERE id = NEW.journal_id;

        IF NOT FOUND OR journal_status <> 'draft' THEN
            RAISE EXCEPTION
                'Ledger entries can only be added to draft journals';
        END IF;

        SELECT user_id
        INTO account_user_id
        FROM ledger_accounts
        WHERE id = NEW.ledger_account_id;

        IF account_user_id IS NOT NULL
           AND account_user_id <> journal_user_id THEN

            RAISE EXCEPTION
                'Ledger account does not belong to journal owner';
        END IF;

    END IF;

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd


-- ==========================================
-- 6. PROTECT POSTED LEDGER JOURNALS
-- ==========================================

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION guard_posted_ledger_journals()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.status = 'posted' THEN
        RAISE EXCEPTION
            'Posted ledger journals cannot be modified or deleted';
    END IF;

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd


-- ==========================================
-- 7. CREATE LEDGER TRIGGERS
-- ==========================================

CREATE CONSTRAINT TRIGGER ledger_journal_balance_check
AFTER INSERT OR UPDATE ON ledger_journals
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION enforce_posted_ledger_journal_balance();


CREATE TRIGGER ledger_entries_immutability_guard
BEFORE INSERT OR UPDATE OR DELETE ON ledger_entries
FOR EACH ROW
EXECUTE FUNCTION guard_ledger_entry_changes();


CREATE TRIGGER ledger_journals_immutability_guard
BEFORE UPDATE OR DELETE ON ledger_journals
FOR EACH ROW
EXECUTE FUNCTION guard_posted_ledger_journals();


-- +goose Down

DROP TRIGGER IF EXISTS ledger_journals_immutability_guard
ON ledger_journals;

DROP TRIGGER IF EXISTS ledger_entries_immutability_guard
ON ledger_entries;

DROP TRIGGER IF EXISTS ledger_journal_balance_check
ON ledger_journals;

DROP FUNCTION IF EXISTS guard_posted_ledger_journals();

DROP FUNCTION IF EXISTS guard_ledger_entry_changes();

DROP FUNCTION IF EXISTS enforce_posted_ledger_journal_balance();

DROP TABLE IF EXISTS ledger_entries;

DROP TABLE IF EXISTS ledger_journals;

DROP TABLE IF EXISTS ledger_accounts;