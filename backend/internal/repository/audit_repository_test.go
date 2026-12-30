package repository

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func setupTestDB(t *testing.T) (*pgxpool.Pool, database.TxManager) {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:admin@localhost:5432/gobanking?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := database.NewPool(ctx, database.PoolOptions{
		DatabaseURL: dbURL,
		MaxConns:    8,
		MinConns:    1,
	})
	if err != nil {
		if os.Getenv("TEST_DATABASE_URL") == "" {
			t.Skipf("skipping postgres integration test: %v", err)
		}
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	if err := database.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	return pool, database.NewTxManager(pool)
}

func TestAuditRepository_CreateListAndImmutabilityTrigger(t *testing.T) {
	pool, txMgr := setupTestDB(t)
	ctx := context.Background()

	repo := NewAuditRepository(txMgr)

	// Insert a real actor user so foreign key actor_user_id is satisfied.
	var actorID uuid.UUID
	email := "audit-admin-" + uuid.NewString() + "@example.com"
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (email, password_hash, full_name, role)
		VALUES ($1, 'hashed', 'Audit Admin', 'ADMIN')
		RETURNING id
	`, email).Scan(&actorID); err != nil {
		t.Fatalf("insert actor user: %v", err)
	}

	role := domain.RoleAdmin
	entityID := uuid.New()
	entry := &domain.AuditLog{
		ActorUserID: &actorID,
		ActorRole:   &role,
		Action:      domain.AuditAccountOpened,
		EntityType:  domain.EntityAccount,
		EntityID:    &entityID,
		NewValues:   json.RawMessage(`{"account_type":"CHECKING","currency":"USD"}`),
		IPAddress:   "127.0.0.1",
		UserAgent:   "GoTest/1.0",
		RequestID:   "req-" + uuid.NewString(),
	}

	if err := repo.Create(ctx, entry); err != nil {
		t.Fatalf("Create audit log failed: %v", err)
	}
	if entry.ID == uuid.Nil {
		t.Fatalf("expected generated UUID for audit log")
	}

	// Verify filtered List returns the exact entry.
	res, err := repo.List(ctx, domain.AuditFilter{
		ActorUserID: &actorID,
		EntityType:  domain.EntityAccount,
		EntityID:    &entityID,
		Action:      domain.AuditAccountOpened,
		Pagination:  domain.PaginationParams{Page: 1, PageSize: 10},
	})
	if err != nil {
		t.Fatalf("List audit logs failed: %v", err)
	}
	if res.TotalCount != 1 || len(res.Items) != 1 {
		t.Fatalf("expected 1 audit log, got total=%d len=%d", res.TotalCount, len(res.Items))
	}
	if res.Items[0].ID != entry.ID {
		t.Errorf("expected audit log ID %s, got %s", entry.ID, res.Items[0].ID)
	}

	// Verify PostgreSQL immutability trigger blocks UPDATE and DELETE on audit_logs!
	_, updErr := pool.Exec(ctx, `UPDATE audit_logs SET action = 'TAMPERED' WHERE id = $1`, entry.ID)
	if updErr == nil {
		t.Fatalf("expected UPDATE on audit_logs to be rejected by immutability trigger")
	}
	var pgErr *pgconn.PgError
	if !errors.As(updErr, &pgErr) || pgErr.Code != "55000" {
		t.Fatalf("expected SQLSTATE 55000 on audit_logs UPDATE, got %v", updErr)
	}

	_, delErr := pool.Exec(ctx, `DELETE FROM audit_logs WHERE id = $1`, entry.ID)
	if delErr == nil {
		t.Fatalf("expected DELETE on audit_logs to be rejected by immutability trigger")
	}
}
