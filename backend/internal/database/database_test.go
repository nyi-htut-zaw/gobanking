package database

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func getTestDatabaseURL() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	return "postgres://postgres:admin@localhost:5432/gobanking?sslmode=disable"
}

func TestMigrationsAndTxManager_Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := NewPool(ctx, PoolOptions{
		DatabaseURL: getTestDatabaseURL(),
		MaxConns:    5,
		MinConns:    1,
	})
	if err != nil {
		if os.Getenv("TEST_DATABASE_URL") == "" {
			t.Skipf("skipping postgres integration test (no reachable database and TEST_DATABASE_URL unset): %v", err)
		}
		t.Fatalf("connect test database: %v", err)
	}
	defer pool.Close()

	// Run migrations twice to verify idempotency.
	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("first RunMigrations failed: %v", err)
	}
	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("second idempotent RunMigrations failed: %v", err)
	}

	txMgr := NewTxManager(pool)

	// 1. Verify Rollback on returned error leaves zero persisted rows.
	rollbackEmail := "rollback-" + uuid.NewString() + "@example.com"
	intentionalErr := errors.New("simulated service failure")

	err = txMgr.WithTx(ctx, func(txCtx context.Context) error {
		_, execErr := txMgr.Conn(txCtx).Exec(txCtx, `
			INSERT INTO users (email, password_hash, full_name, role)
			VALUES ($1, 'hash', 'Rollback User', 'CUSTOMER')
		`, rollbackEmail)
		if execErr != nil {
			return execErr
		}
		// Nested WithTx joins outer transaction seamlessly.
		return txMgr.WithTx(txCtx, func(innerCtx context.Context) error {
			return intentionalErr
		})
	})
	if !errors.Is(err, intentionalErr) {
		t.Fatalf("expected intentionalErr, got %v", err)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE email = $1`, rollbackEmail).Scan(&count); err != nil {
		t.Fatalf("query after rollback failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 rows after rollback, found %d", count)
	}

	// 2. Verify Commit persists writes and PostgreSQL enforces chk_accounts_non_negative_balance.
	commitEmail := "commit-" + uuid.NewString() + "@example.com"
	custNum := "CUST-" + uuid.NewString()[:12]
	acctNum := "ACC-" + uuid.NewString()[:12]
	var accountID uuid.UUID

	err = txMgr.WithTx(ctx, func(txCtx context.Context) error {
		var userID, customerID uuid.UUID
		if err := txMgr.Conn(txCtx).QueryRow(txCtx, `
			INSERT INTO users (email, password_hash, full_name, role)
			VALUES ($1, 'hash', 'Commit User', 'CUSTOMER')
			RETURNING id
		`, commitEmail).Scan(&userID); err != nil {
			return err
		}
		if err := txMgr.Conn(txCtx).QueryRow(txCtx, `
			INSERT INTO customers (user_id, customer_number, first_name, last_name, email, phone, kyc_status)
			VALUES ($1, $2, 'Commit', 'User', $3, '+15550001111', 'VERIFIED')
			RETURNING id
		`, userID, custNum, commitEmail).Scan(&customerID); err != nil {
			return err
		}
		return txMgr.Conn(txCtx).QueryRow(txCtx, `
			INSERT INTO accounts (customer_id, account_number, account_type, currency, balance_minor)
			VALUES ($1, $2, 'CHECKING', 'USD', 5000)
			RETURNING id
		`, customerID, acctNum).Scan(&accountID)
	})
	if err != nil {
		t.Fatalf("commit WithTx failed: %v", err)
	}

	// Attempt to force a negative balance directly in SQL — PostgreSQL CHECK constraint must block it!
	_, negErr := pool.Exec(ctx, `UPDATE accounts SET balance_minor = -1 WHERE id = $1`, accountID)
	if negErr == nil {
		t.Fatalf("expected PostgreSQL CHECK constraint to reject negative balance_minor")
	}
	var pgErr *pgconn.PgError
	if !errors.As(negErr, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("expected PgError check_violation (23514), got: %v", negErr)
	}
}
