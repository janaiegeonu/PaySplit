-- +goose Up

-- ==========================================
-- 1. ADD COMPOSITE KEYS FOR OWNERSHIP SAFETY
-- ==========================================

ALTER TABLE salary_accounts
ADD CONSTRAINT salary_accounts_id_user_unique
UNIQUE (id, user_id);

ALTER TABLE split_rules
ADD CONSTRAINT split_rules_id_user_unique
UNIQUE (id, user_id);


-- ==========================================
-- 2. PAYMENT PROVIDER EVENTS
-- ==========================================

CREATE TABLE provider_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    provider VARCHAR(80) NOT NULL,

    environment VARCHAR(20) NOT NULL
        CHECK (environment IN ('sandbox', 'live')),

    external_event_id VARCHAR(200) NOT NULL,

    event_type VARCHAR(100) NOT NULL,

    provider_reference VARCHAR(200),

    payload_hash CHAR(64) NOT NULL
        CHECK (payload_hash ~ '^[a-f0-9]{64}$'),

    -- Store only a sanitised payload.
    -- Never store unencrypted BVN, NIN, passwords or secrets here.
    sanitized_payload JSONB,

    signature_verified BOOLEAN NOT NULL DEFAULT FALSE,

    processing_status VARCHAR(20) NOT NULL DEFAULT 'received'
        CHECK (
            processing_status IN (
                'received',
                'processing',
                'processed',
                'failed',
                'ignored'
            )
        ),

    failure_reason TEXT,

    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    processed_at TIMESTAMPTZ,

    UNIQUE (provider, environment, external_event_id)
);

CREATE INDEX provider_events_status_idx
ON provider_events(processing_status, received_at);


-- ==========================================
-- 3. IDEMPOTENCY KEYS
-- ==========================================

CREATE TABLE idempotency_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    scope VARCHAR(120) NOT NULL,

    idempotency_key VARCHAR(200) NOT NULL,

    actor_user_id UUID REFERENCES users(id) ON DELETE RESTRICT,

    operation VARCHAR(120) NOT NULL,

    request_hash CHAR(64) NOT NULL
        CHECK (request_hash ~ '^[a-f0-9]{64}$'),

    status VARCHAR(20) NOT NULL DEFAULT 'in_progress'
        CHECK (
            status IN ('in_progress', 'completed', 'failed')
        ),

    resource_type VARCHAR(80),

    resource_id UUID,

    response_status SMALLINT
        CHECK (
            response_status IS NULL
            OR response_status BETWEEN 100 AND 599
        ),

    expires_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (scope, idempotency_key)
);

CREATE INDEX idempotency_keys_actor_idx
ON idempotency_keys(actor_user_id, created_at DESC);


-- ==========================================
-- 4. INCOMING SALARY PAYMENTS
-- ==========================================

CREATE TABLE salary_payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    salary_account_id UUID NOT NULL,

    provider VARCHAR(80) NOT NULL,

    environment VARCHAR(20) NOT NULL
        CHECK (environment IN ('sandbox', 'live')),

    provider_payment_reference VARCHAR(200) NOT NULL,

    provider_event_id UUID UNIQUE
        REFERENCES provider_events(id) ON DELETE RESTRICT,

    payment_origin VARCHAR(20) NOT NULL DEFAULT 'provider'
        CHECK (
            payment_origin IN ('provider', 'admin_sandbox')
        ),

    amount_kobo BIGINT NOT NULL
        CHECK (amount_kobo > 0),

    currency_code CHAR(3) NOT NULL DEFAULT 'NGN',

    status VARCHAR(30) NOT NULL DEFAULT 'pending'
        CHECK (
            status IN (
                'pending',
                'confirmed',
                'failed',
                'reversed',
                'requires_reconciliation'
            )
        ),

    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    confirmed_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (id, user_id),

    UNIQUE (
        provider,
        environment,
        provider_payment_reference
    ),

    FOREIGN KEY (salary_account_id, user_id)
        REFERENCES salary_accounts(id, user_id)
        ON DELETE RESTRICT,

    CHECK (
        status <> 'confirmed'
        OR confirmed_at IS NOT NULL
    ),

    CHECK (
        payment_origin <> 'admin_sandbox'
        OR environment = 'sandbox'
    )
);

CREATE INDEX salary_payments_user_date_idx
ON salary_payments(user_id, received_at DESC);

CREATE INDEX salary_payments_account_idx
ON salary_payments(salary_account_id, status);


-- ==========================================
-- 5. SPLIT EXECUTIONS
-- ==========================================

CREATE TABLE split_executions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    execution_type VARCHAR(20) NOT NULL
        CHECK (
            execution_type IN ('automatic', 'manual')
        ),

    salary_payment_id UUID,

    status VARCHAR(30) NOT NULL DEFAULT 'pending'
        CHECK (
            status IN (
                'pending',
                'processing',
                'successful',
                'partially_completed',
                'failed',
                'requires_reconciliation'
            )
        ),

    -- Percentage calculations use an explicitly recorded base.
    percentage_basis_kobo BIGINT NOT NULL
        CHECK (percentage_basis_kobo >= 0),

    -- Total salary funds eligible for this execution.
    eligible_amount_kobo BIGINT NOT NULL
        CHECK (eligible_amount_kobo > 0),

    started_at TIMESTAMPTZ,

    completed_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (id, user_id),

    FOREIGN KEY (salary_payment_id, user_id)
        REFERENCES salary_payments(id, user_id)
        ON DELETE RESTRICT,

    CHECK (
        (
            execution_type = 'automatic'
            AND salary_payment_id IS NOT NULL
        )
        OR
        (
            execution_type = 'manual'
            AND salary_payment_id IS NULL
        )
    ),

    CHECK (
        status NOT IN ('successful', 'partially_completed', 'failed')
        OR completed_at IS NOT NULL
    )
);

-- A salary payment can trigger only one automatic split.
CREATE UNIQUE INDEX split_executions_salary_payment_unique_idx
ON split_executions(salary_payment_id)
WHERE salary_payment_id IS NOT NULL;

CREATE INDEX split_executions_user_date_idx
ON split_executions(user_id, created_at DESC);


-- ==========================================
-- 6. EXECUTION FUNDING SOURCES
-- ==========================================

CREATE TABLE split_execution_funding (
    execution_id UUID NOT NULL,

    user_id UUID NOT NULL,

    salary_payment_id UUID NOT NULL,

    funded_amount_kobo BIGINT NOT NULL
        CHECK (funded_amount_kobo > 0),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (execution_id, salary_payment_id),

    FOREIGN KEY (execution_id, user_id)
        REFERENCES split_executions(id, user_id)
        ON DELETE RESTRICT,

    FOREIGN KEY (salary_payment_id, user_id)
        REFERENCES salary_payments(id, user_id)
        ON DELETE RESTRICT
);

CREATE INDEX split_execution_funding_payment_idx
ON split_execution_funding(salary_payment_id);


-- ==========================================
-- 7. FINANCIAL TRANSACTIONS
-- ==========================================

CREATE TABLE transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    reference VARCHAR(80) NOT NULL UNIQUE,

    transaction_type VARCHAR(30) NOT NULL
        CHECK (
            transaction_type IN (
                'salary_credit',
                'admin_test_payin',
                'wallet_allocation',
                'beneficiary_transfer',
                'wallet_to_salary',
                'fee',
                'refund',
                'reversal'
            )
        ),

    status VARCHAR(30) NOT NULL DEFAULT 'pending'
        CHECK (
            status IN (
                'pending',
                'processing',
                'succeeded',
                'failed',
                'reversed',
                'requires_reconciliation'
            )
        ),

    amount_kobo BIGINT NOT NULL
        CHECK (amount_kobo > 0),

    fee_kobo BIGINT NOT NULL DEFAULT 0
        CHECK (fee_kobo >= 0),

    currency_code CHAR(3) NOT NULL DEFAULT 'NGN',

    description TEXT,

    source_description VARCHAR(200),

    destination_description VARCHAR(200),

    salary_payment_id UUID,

    split_execution_id UUID,

    provider VARCHAR(80),

    provider_environment VARCHAR(20)
        CHECK (
            provider_environment IS NULL
            OR provider_environment IN ('sandbox', 'live')
        ),

    provider_reference VARCHAR(200),

    reversal_of_transaction_id UUID,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    completed_at TIMESTAMPTZ,

    UNIQUE (id, user_id),

    FOREIGN KEY (salary_payment_id, user_id)
        REFERENCES salary_payments(id, user_id)
        ON DELETE RESTRICT,

    FOREIGN KEY (split_execution_id, user_id)
        REFERENCES split_executions(id, user_id)
        ON DELETE RESTRICT,

    FOREIGN KEY (reversal_of_transaction_id, user_id)
        REFERENCES transactions(id, user_id)
        ON DELETE RESTRICT,

    -- Salary credits and admin test pay-ins must identify
    -- their corresponding incoming salary payment.
    CHECK (
        (
            transaction_type IN ('salary_credit', 'admin_test_payin')
            AND salary_payment_id IS NOT NULL
        )
        OR
        (
            transaction_type NOT IN ('salary_credit', 'admin_test_payin')
            AND salary_payment_id IS NULL
        )
    ),

    -- Split-generated allocations must reference an execution.
    CHECK (
        transaction_type NOT IN (
            'wallet_allocation',
            'beneficiary_transfer'
        )
        OR split_execution_id IS NOT NULL
    ),

    CHECK (
        (provider_reference IS NULL)
        OR (
            provider IS NOT NULL
            AND provider_environment IS NOT NULL
        )
    )
);

CREATE UNIQUE INDEX transactions_salary_payment_unique_idx
ON transactions(salary_payment_id)
WHERE salary_payment_id IS NOT NULL;

CREATE UNIQUE INDEX transactions_provider_reference_unique_idx
ON transactions(provider, provider_environment, provider_reference)
WHERE provider_reference IS NOT NULL;

CREATE INDEX transactions_user_date_idx
ON transactions(user_id, created_at DESC);

CREATE INDEX transactions_user_status_idx
ON transactions(user_id, status);


-- ==========================================
-- 8. INDIVIDUAL SPLIT ALLOCATIONS
-- ==========================================

CREATE TABLE split_allocations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    split_execution_id UUID NOT NULL,

    user_id UUID NOT NULL,

    split_rule_id UUID NOT NULL,

    transaction_id UUID UNIQUE,

    -- Historical snapshots preserve what the rule meant
    -- at the time this execution happened.
    rule_name_snapshot VARCHAR(100) NOT NULL,

    destination_type_snapshot VARCHAR(20) NOT NULL
        CHECK (
            destination_type_snapshot IN ('wallet', 'beneficiary')
        ),

    destination_id_snapshot UUID NOT NULL,

    destination_name_snapshot VARCHAR(160) NOT NULL,

    allocation_type_snapshot VARCHAR(20) NOT NULL
        CHECK (
            allocation_type_snapshot IN ('fixed', 'percentage')
        ),

    fixed_amount_kobo_snapshot BIGINT,

    percentage_basis_points_snapshot INTEGER,

    priority_snapshot SMALLINT NOT NULL
        CHECK (priority_snapshot BETWEEN 1 AND 10),

    requested_amount_kobo BIGINT NOT NULL
        CHECK (requested_amount_kobo >= 0),

    allocated_amount_kobo BIGINT NOT NULL DEFAULT 0
        CHECK (allocated_amount_kobo >= 0),

    status VARCHAR(30) NOT NULL DEFAULT 'pending'
        CHECK (
            status IN (
                'pending',
                'successful',
                'pending_confirmation',
                'failed',
                'skipped_insufficient_funds'
            )
        ),

    failure_reason TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    FOREIGN KEY (split_execution_id, user_id)
        REFERENCES split_executions(id, user_id)
        ON DELETE RESTRICT,

    FOREIGN KEY (split_rule_id, user_id)
        REFERENCES split_rules(id, user_id)
        ON DELETE RESTRICT,

    FOREIGN KEY (transaction_id, user_id)
        REFERENCES transactions(id, user_id)
        ON DELETE RESTRICT,

    UNIQUE (split_execution_id, split_rule_id),

    CHECK (
        allocated_amount_kobo <= requested_amount_kobo
    ),

    CHECK (
        (
            allocation_type_snapshot = 'fixed'
            AND fixed_amount_kobo_snapshot IS NOT NULL
            AND fixed_amount_kobo_snapshot > 0
            AND percentage_basis_points_snapshot IS NULL
        )
        OR
        (
            allocation_type_snapshot = 'percentage'
            AND percentage_basis_points_snapshot BETWEEN 1 AND 10000
            AND fixed_amount_kobo_snapshot IS NULL
        )
    ),

    CHECK (
        status <> 'successful'
        OR (
            transaction_id IS NOT NULL
            AND allocated_amount_kobo > 0
        )
    ),

    CHECK (
        status <> 'skipped_insufficient_funds'
        OR allocated_amount_kobo = 0
    )
);

CREATE INDEX split_allocations_execution_idx
ON split_allocations(split_execution_id, priority_snapshot);

CREATE INDEX split_allocations_rule_idx
ON split_allocations(split_rule_id, created_at DESC);


-- ==========================================
-- 9. EXTERNAL TRANSFER ATTEMPTS
-- ==========================================

CREATE TABLE transfer_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    transaction_id UUID NOT NULL
        REFERENCES transactions(id) ON DELETE RESTRICT,

    provider VARCHAR(80) NOT NULL,

    environment VARCHAR(20) NOT NULL
        CHECK (environment IN ('sandbox', 'live')),

    attempt_number SMALLINT NOT NULL
        CHECK (attempt_number > 0),

    provider_idempotency_key VARCHAR(200),

    provider_reference VARCHAR(200),

    status VARCHAR(30) NOT NULL DEFAULT 'initiated'
        CHECK (
            status IN (
                'initiated',
                'pending',
                'succeeded',
                'failed',
                'unknown',
                'reconciled'
            )
        ),

    provider_response_code VARCHAR(80),

    failure_code VARCHAR(80),

    failure_message TEXT,

    initiated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    completed_at TIMESTAMPTZ,

    UNIQUE (transaction_id, attempt_number)
);

CREATE UNIQUE INDEX transfer_attempts_provider_idempotency_unique_idx
ON transfer_attempts(provider, environment, provider_idempotency_key)
WHERE provider_idempotency_key IS NOT NULL;

CREATE INDEX transfer_attempts_status_idx
ON transfer_attempts(status, initiated_at);


-- ==========================================
-- 10. AUDIT LOGS
-- ==========================================

CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    actor_type VARCHAR(20) NOT NULL
        CHECK (
            actor_type IN ('user', 'admin', 'system', 'provider')
        ),

    -- actor_id is polymorphic: it identifies a user,
    -- administrator, system process or provider.
    actor_id UUID,

    action VARCHAR(120) NOT NULL,

    entity_type VARCHAR(100) NOT NULL,

    entity_id UUID,

    before_state JSONB,

    after_state JSONB,

    metadata JSONB NOT NULL DEFAULT '{}'::JSONB,

    ip_address INET,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX audit_logs_entity_idx
ON audit_logs(entity_type, entity_id, created_at DESC);

CREATE INDEX audit_logs_actor_idx
ON audit_logs(actor_type, actor_id, created_at DESC);


-- +goose Down

DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS transfer_attempts;
DROP TABLE IF EXISTS split_allocations;
DROP TABLE IF EXISTS transactions;
DROP TABLE IF EXISTS split_execution_funding;
DROP TABLE IF EXISTS split_executions;
DROP TABLE IF EXISTS salary_payments;
DROP TABLE IF EXISTS idempotency_keys;
DROP TABLE IF EXISTS provider_events;

ALTER TABLE split_rules
DROP CONSTRAINT split_rules_id_user_unique;

ALTER TABLE salary_accounts
DROP CONSTRAINT salary_accounts_id_user_unique;