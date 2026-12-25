-- +goose Up

-- ==========================================
-- 1. USERS
-- ==========================================

CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    public_id VARCHAR(32) NOT NULL UNIQUE,

    first_name VARCHAR(80) NOT NULL
        CHECK (LENGTH(BTRIM(first_name)) > 0),

    last_name VARCHAR(80) NOT NULL
        CHECK (LENGTH(BTRIM(last_name)) > 0),

    email VARCHAR(254) NOT NULL
        CHECK (LENGTH(BTRIM(email)) > 0),

    password_hash TEXT NOT NULL,

    email_verified_at TIMESTAMPTZ,

    account_status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (account_status IN ('active', 'suspended', 'closed')),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX users_email_unique_idx
ON users (LOWER(BTRIM(email)));


-- ==========================================
-- 2. USER PROFILES
-- ==========================================

CREATE TABLE user_profiles (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,

    country_code CHAR(2),

    phone_number VARCHAR(30),

    expected_salary_day SMALLINT
        CHECK (
            expected_salary_day IS NULL
            OR expected_salary_day BETWEEN 1 AND 31
        ),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);


-- ==========================================
-- 3. EMAIL VERIFICATION TOKENS
-- ==========================================

CREATE TABLE email_verification_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    token_hash CHAR(64) NOT NULL UNIQUE
        CHECK (token_hash ~ '^[a-f0-9]{64}$'),

    expires_at TIMESTAMPTZ NOT NULL,

    consumed_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CHECK (expires_at > created_at)
);

CREATE INDEX email_tokens_user_idx
ON email_verification_tokens(user_id, created_at DESC);


-- ==========================================
-- 4. USER SESSIONS
-- ==========================================

CREATE TABLE user_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    token_hash CHAR(64) NOT NULL UNIQUE
        CHECK (token_hash ~ '^[a-f0-9]{64}$'),

    expires_at TIMESTAMPTZ NOT NULL,

    revoked_at TIMESTAMPTZ,

    ip_address INET,

    user_agent TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CHECK (expires_at > created_at)
);

CREATE INDEX user_sessions_user_idx
ON user_sessions(user_id, expires_at)
WHERE revoked_at IS NULL;


-- ==========================================
-- 5. KYC CASES
-- ==========================================

CREATE TABLE kyc_cases (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,

    country_code CHAR(2) NOT NULL,

    identity_type VARCHAR(20)
        CHECK (
            identity_type IS NULL
            OR identity_type IN ('bvn', 'nin', 'passport', 'national_id', 'other')
        ),

    provider VARCHAR(80),

    provider_reference TEXT,

    masked_identifier VARCHAR(20),

    status VARCHAR(30) NOT NULL DEFAULT 'not_started'
        CHECK (
            status IN (
                'not_started',
                'in_progress',
                'pending_review',
                'action_required',
                'approved',
                'rejected',
                'reverification_required'
            )
        ),

    liveness_status VARCHAR(20) NOT NULL DEFAULT 'not_started'
        CHECK (
            liveness_status IN (
                'not_started',
                'pending',
                'passed',
                'failed',
                'not_required'
            )
        ),

    submitted_at TIMESTAMPTZ,

    reviewed_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX kyc_provider_reference_unique_idx
ON kyc_cases(provider, provider_reference)
WHERE provider_reference IS NOT NULL;


-- ==========================================
-- 6. SALARY ACCOUNTS
-- ==========================================

CREATE TABLE salary_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE RESTRICT,

    provider VARCHAR(80) NOT NULL,

    provider_account_id TEXT,

    account_name VARCHAR(160),

    account_number_ciphertext BYTEA,

    account_number_last4 CHAR(4)
        CHECK (
            account_number_last4 IS NULL
            OR account_number_last4 ~ '^[0-9]{4}$'
        ),

    bank_name VARCHAR(120),

    bank_code VARCHAR(20),

    currency_code CHAR(3) NOT NULL DEFAULT 'NGN',

    status VARCHAR(20) NOT NULL DEFAULT 'provisioning'
        CHECK (
            status IN ('provisioning', 'provisioned', 'failed', 'suspended')
        ),

    provisioned_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (provider, provider_account_id),

    CHECK (
        status <> 'provisioned'
        OR (
            provider_account_id IS NOT NULL
            AND account_name IS NOT NULL
            AND account_number_ciphertext IS NOT NULL
            AND account_number_last4 IS NOT NULL
            AND bank_name IS NOT NULL
        )
    )
);


-- ==========================================
-- 7. WALLETS
-- ==========================================

CREATE TABLE wallets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    name VARCHAR(100) NOT NULL,

    category VARCHAR(60) NOT NULL,

    target_amount_kobo BIGINT
        CHECK (
            target_amount_kobo IS NULL
            OR target_amount_kobo > 0
        ),

    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'archived')),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (id, user_id)
);

CREATE INDEX wallets_user_idx
ON wallets(user_id, created_at DESC);


-- ==========================================
-- 8. BENEFICIARIES
-- ==========================================

CREATE TABLE beneficiaries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    name VARCHAR(100) NOT NULL,

    category VARCHAR(60) NOT NULL,

    account_name VARCHAR(160) NOT NULL,

    account_number_ciphertext BYTEA NOT NULL,

    account_number_last4 CHAR(4) NOT NULL
        CHECK (account_number_last4 ~ '^[0-9]{4}$'),

    bank_name VARCHAR(120) NOT NULL,

    bank_code VARCHAR(20) NOT NULL,

    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'archived')),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (id, user_id)
);

CREATE INDEX beneficiaries_user_idx
ON beneficiaries(user_id, created_at DESC);


-- ==========================================
-- 9. SPLIT RULES
-- ==========================================

CREATE TABLE split_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    name VARCHAR(100) NOT NULL,

    destination_type VARCHAR(20) NOT NULL
        CHECK (destination_type IN ('wallet', 'beneficiary')),

    wallet_id UUID,

    beneficiary_id UUID,

    allocation_type VARCHAR(20) NOT NULL
        CHECK (allocation_type IN ('fixed', 'percentage')),

    fixed_amount_kobo BIGINT,

    percentage_basis_points INTEGER,

    priority SMALLINT NOT NULL
        CHECK (priority BETWEEN 1 AND 10),

    status VARCHAR(20) NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'active', 'paused', 'deleted')),

    created_sequence BIGINT GENERATED ALWAYS AS IDENTITY UNIQUE,

    activated_at TIMESTAMPTZ,

    deleted_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    -- A rule must point to exactly one destination.
    CHECK (
        (
            destination_type = 'wallet'
            AND wallet_id IS NOT NULL
            AND beneficiary_id IS NULL
        )
        OR
        (
            destination_type = 'beneficiary'
            AND beneficiary_id IS NOT NULL
            AND wallet_id IS NULL
        )
    ),

    -- Fixed rules store kobo, percentage rules store basis points.
    CHECK (
        (
            allocation_type = 'fixed'
            AND fixed_amount_kobo IS NOT NULL
            AND fixed_amount_kobo > 0
            AND percentage_basis_points IS NULL
        )
        OR
        (
            allocation_type = 'percentage'
            AND percentage_basis_points BETWEEN 1 AND 10000
            AND fixed_amount_kobo IS NULL
        )
    ),

    -- A deleted rule must have a deletion timestamp.
    CHECK (
        (status = 'deleted') = (deleted_at IS NOT NULL)
    ),

    -- Ensure a rule belongs to the same user as its destination.
    FOREIGN KEY (wallet_id, user_id)
        REFERENCES wallets(id, user_id)
        ON DELETE RESTRICT,

    FOREIGN KEY (beneficiary_id, user_id)
        REFERENCES beneficiaries(id, user_id)
        ON DELETE RESTRICT
);

-- A destination can only have one non-deleted split rule.
CREATE UNIQUE INDEX split_rules_wallet_unique_idx
ON split_rules(wallet_id)
WHERE wallet_id IS NOT NULL AND status <> 'deleted';

CREATE UNIQUE INDEX split_rules_beneficiary_unique_idx
ON split_rules(beneficiary_id)
WHERE beneficiary_id IS NOT NULL AND status <> 'deleted';

CREATE INDEX split_rules_user_priority_idx
ON split_rules(user_id, status, priority, created_sequence);


-- +goose Down

DROP TABLE IF EXISTS split_rules;
DROP TABLE IF EXISTS beneficiaries;
DROP TABLE IF EXISTS wallets;
DROP TABLE IF EXISTS salary_accounts;
DROP TABLE IF EXISTS kyc_cases;
DROP TABLE IF EXISTS user_sessions;
DROP TABLE IF EXISTS email_verification_tokens;
DROP TABLE IF EXISTS user_profiles;
DROP TABLE IF EXISTS users;