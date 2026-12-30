-- 000001_init_schema.up.sql
-- Core schema for the Banking Transaction Management System.
-- Monetary balances and amounts are strictly stored as BIGINT minor units (never floating point).

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Automatic updated_at maintenance trigger
CREATE OR REPLACE FUNCTION set_updated_at_timestamp()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Tamper-prevention trigger for append-only financial ledger and audit tables
CREATE OR REPLACE FUNCTION prevent_append_only_mutation()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'Table % is append-only; % operations are prohibited', TG_TABLE_NAME, TG_OP
        USING ERRCODE = '55000';
END;
$$ LANGUAGE plpgsql;

-- 1. USERS
CREATE TABLE IF NOT EXISTS users (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email           VARCHAR(255) NOT NULL UNIQUE,
    password_hash   TEXT NOT NULL,
    full_name       VARCHAR(150) NOT NULL,
    role            VARCHAR(20) NOT NULL
                    CONSTRAINT chk_users_role CHECK (role IN ('ADMIN', 'TELLER', 'CUSTOMER')),
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    last_login_at   TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_role_active ON users(role, is_active);

DROP TRIGGER IF EXISTS trg_users_updated_at ON users;
CREATE TRIGGER trg_users_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at_timestamp();

-- 2. CUSTOMERS
CREATE TABLE IF NOT EXISTS customers (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID UNIQUE REFERENCES users(id) ON DELETE SET NULL,
    customer_number VARCHAR(32) NOT NULL UNIQUE,
    first_name      VARCHAR(100) NOT NULL,
    last_name       VARCHAR(100) NOT NULL,
    email           VARCHAR(255) NOT NULL UNIQUE,
    phone           VARCHAR(32) NOT NULL,
    date_of_birth   DATE,
    address         TEXT NOT NULL DEFAULT '',
    kyc_status      VARCHAR(20) NOT NULL DEFAULT 'PENDING'
                    CONSTRAINT chk_customers_kyc CHECK (kyc_status IN ('PENDING', 'VERIFIED', 'REJECTED')),
    status          VARCHAR(20) NOT NULL DEFAULT 'ACTIVE'
                    CONSTRAINT chk_customers_status CHECK (status IN ('ACTIVE', 'SUSPENDED', 'CLOSED')),
    created_by      UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_customers_user_id ON customers(user_id);
CREATE INDEX IF NOT EXISTS idx_customers_status_kyc ON customers(status, kyc_status);
CREATE INDEX IF NOT EXISTS idx_customers_created_at ON customers(created_at DESC);

DROP TRIGGER IF EXISTS trg_customers_updated_at ON customers;
CREATE TRIGGER trg_customers_updated_at
    BEFORE UPDATE ON customers
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at_timestamp();

-- 3. ACCOUNTS
CREATE TABLE IF NOT EXISTS accounts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id     UUID NOT NULL REFERENCES customers(id) ON DELETE RESTRICT,
    account_number  VARCHAR(24) NOT NULL UNIQUE,
    account_type    VARCHAR(20) NOT NULL
                    CONSTRAINT chk_accounts_type CHECK (account_type IN ('CHECKING', 'SAVINGS', 'BUSINESS')),
    currency        CHAR(3) NOT NULL DEFAULT 'USD'
                    CONSTRAINT chk_accounts_currency CHECK (currency ~ '^[A-Z]{3}$'),
    balance_minor   BIGINT NOT NULL DEFAULT 0
                    CONSTRAINT chk_accounts_non_negative_balance CHECK (balance_minor >= 0),
    status          VARCHAR(20) NOT NULL DEFAULT 'ACTIVE'
                    CONSTRAINT chk_accounts_status CHECK (status IN ('ACTIVE', 'FROZEN', 'CLOSED')),
    version         BIGINT NOT NULL DEFAULT 1,
    opened_by       UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at       TIMESTAMPTZ,
    CONSTRAINT chk_accounts_closed_zero_balance
        CHECK (status <> 'CLOSED' OR balance_minor = 0)
);

CREATE INDEX IF NOT EXISTS idx_accounts_customer_id ON accounts(customer_id);
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);

DROP TRIGGER IF EXISTS trg_accounts_updated_at ON accounts;
CREATE TRIGGER trg_accounts_updated_at
    BEFORE UPDATE ON accounts
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at_timestamp();

-- 4. TRANSACTIONS
CREATE TABLE IF NOT EXISTS transactions (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reference_number        VARCHAR(36) NOT NULL UNIQUE,
    idempotency_key         VARCHAR(128) NOT NULL UNIQUE,
    type                    VARCHAR(20) NOT NULL
                            CONSTRAINT chk_tx_type CHECK (type IN ('DEPOSIT', 'WITHDRAWAL', 'TRANSFER')),
    status                  VARCHAR(20) NOT NULL
                            CONSTRAINT chk_tx_status CHECK (status IN ('COMPLETED', 'FAILED', 'REVERSED')),
    source_account_id       UUID REFERENCES accounts(id) ON DELETE RESTRICT,
    destination_account_id  UUID REFERENCES accounts(id) ON DELETE RESTRICT,
    amount_minor            BIGINT NOT NULL
                            CONSTRAINT chk_tx_positive_amount CHECK (amount_minor > 0),
    currency                CHAR(3) NOT NULL,
    description             VARCHAR(255) NOT NULL DEFAULT '',
    initiated_by            UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    metadata                JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_tx_accounts_by_type CHECK (
        (type = 'DEPOSIT'    AND source_account_id IS NULL     AND destination_account_id IS NOT NULL) OR
        (type = 'WITHDRAWAL' AND source_account_id IS NOT NULL AND destination_account_id IS NULL)     OR
        (type = 'TRANSFER'   AND source_account_id IS NOT NULL AND destination_account_id IS NOT NULL
                             AND source_account_id <> destination_account_id)
    )
);

CREATE INDEX IF NOT EXISTS idx_transactions_source_created ON transactions(source_account_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_transactions_dest_created ON transactions(destination_account_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_transactions_created_type ON transactions(created_at DESC, type);
CREATE INDEX IF NOT EXISTS idx_transactions_initiated_by ON transactions(initiated_by, created_at DESC);

-- 5. LEDGER_ENTRIES (Immutable double-entry/account balance proof rows)
CREATE TABLE IF NOT EXISTS ledger_entries (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id          UUID NOT NULL REFERENCES transactions(id) ON DELETE RESTRICT,
    account_id              UUID NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    entry_type              VARCHAR(10) NOT NULL
                            CONSTRAINT chk_ledger_entry_type CHECK (entry_type IN ('DEBIT', 'CREDIT')),
    amount_minor            BIGINT NOT NULL
                            CONSTRAINT chk_ledger_positive_amount CHECK (amount_minor > 0),
    currency                CHAR(3) NOT NULL,
    balance_before_minor    BIGINT NOT NULL CHECK (balance_before_minor >= 0),
    balance_after_minor     BIGINT NOT NULL CHECK (balance_after_minor >= 0),
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_ledger_balance_transition CHECK (
        (entry_type = 'CREDIT' AND balance_after_minor = balance_before_minor + amount_minor) OR
        (entry_type = 'DEBIT'  AND balance_after_minor = balance_before_minor - amount_minor)
    )
);

CREATE INDEX IF NOT EXISTS idx_ledger_account_created ON ledger_entries(account_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ledger_transaction_id ON ledger_entries(transaction_id);

DROP TRIGGER IF EXISTS trg_ledger_entries_immutable ON ledger_entries;
CREATE TRIGGER trg_ledger_entries_immutable
    BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW
    EXECUTE FUNCTION prevent_append_only_mutation();

-- 6. IDEMPOTENCY_KEYS
CREATE TABLE IF NOT EXISTS idempotency_keys (
    key             VARCHAR(128) PRIMARY KEY,
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    endpoint        VARCHAR(128) NOT NULL,
    request_hash    CHAR(64) NOT NULL,
    transaction_id  UUID REFERENCES transactions(id) ON DELETE SET NULL,
    response_status INT NOT NULL,
    response_body   JSONB NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at      TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours')
);

CREATE INDEX IF NOT EXISTS idx_idempotency_user_created ON idempotency_keys(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_idempotency_expires_at ON idempotency_keys(expires_at);

-- 7. AUDIT_LOGS (Immutable security & domain event log)
CREATE TABLE IF NOT EXISTS audit_logs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_user_id   UUID REFERENCES users(id) ON DELETE SET NULL,
    actor_role      VARCHAR(20),
    action          VARCHAR(64) NOT NULL,
    entity_type     VARCHAR(32) NOT NULL,
    entity_id       UUID,
    old_values      JSONB,
    new_values      JSONB,
    ip_address      VARCHAR(45) NOT NULL DEFAULT '',
    user_agent      TEXT NOT NULL DEFAULT '',
    request_id      VARCHAR(64) NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_entity ON audit_logs(entity_type, entity_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_actor ON audit_logs(actor_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action_created ON audit_logs(action, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs(created_at DESC);

DROP TRIGGER IF EXISTS trg_audit_logs_immutable ON audit_logs;
CREATE TRIGGER trg_audit_logs_immutable
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW
    EXECUTE FUNCTION prevent_append_only_mutation();
