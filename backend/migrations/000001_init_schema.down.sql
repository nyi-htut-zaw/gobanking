-- 000001_init_schema.down.sql

DROP TRIGGER IF EXISTS trg_audit_logs_immutable ON audit_logs;
DROP TABLE IF EXISTS audit_logs;

DROP TABLE IF EXISTS idempotency_keys;

DROP TRIGGER IF EXISTS trg_ledger_entries_immutable ON ledger_entries;
DROP TABLE IF EXISTS ledger_entries;

DROP TABLE IF EXISTS transactions;

DROP TRIGGER IF EXISTS trg_accounts_updated_at ON accounts;
DROP TABLE IF EXISTS accounts;

DROP TRIGGER IF EXISTS trg_customers_updated_at ON customers;
DROP TABLE IF EXISTS customers;

DROP TRIGGER IF EXISTS trg_users_updated_at ON users;
DROP TABLE IF EXISTS users;

DROP FUNCTION IF EXISTS prevent_append_only_mutation();
DROP FUNCTION IF EXISTS set_updated_at_timestamp();
