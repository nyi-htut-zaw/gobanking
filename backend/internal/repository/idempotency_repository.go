package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/jackc/pgx/v5"
)

// IdempotencyRepository manages transaction-scoped key locking and response deduplication in PostgreSQL.
type IdempotencyRepository interface {
	AcquireKeyLock(ctx context.Context, key string) error
	Get(ctx context.Context, key string) (*domain.IdempotencyRecord, error)
	Save(ctx context.Context, rec *domain.IdempotencyRecord) error
}

// PgIdempotencyRepository implements IdempotencyRepository over pgx and TxManager.
type PgIdempotencyRepository struct {
	txMgr database.TxManager
}

// NewIdempotencyRepository constructs a PgIdempotencyRepository.
func NewIdempotencyRepository(txMgr database.TxManager) *PgIdempotencyRepository {
	return &PgIdempotencyRepository{txMgr: txMgr}
}

// AcquireKeyLock takes a PostgreSQL transaction-scoped advisory lock derived from key.
// Concurrent requests carrying the same Idempotency-Key serialize cleanly without race conditions.
func (r *PgIdempotencyRepository) AcquireKeyLock(ctx context.Context, key string) error {
	if _, err := r.txMgr.Conn(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, key); err != nil {
		return fmt.Errorf("acquire idempotency advisory lock: %w", err)
	}
	return nil
}

// Get retrieves an existing idempotency record by key, returning (nil, nil) if none exists.
func (r *PgIdempotencyRepository) Get(ctx context.Context, key string) (*domain.IdempotencyRecord, error) {
	var rec domain.IdempotencyRecord
	var bodyBytes []byte
	err := r.txMgr.Conn(ctx).QueryRow(ctx, `
		SELECT
			key, user_id, endpoint, request_hash, transaction_id,
			response_status, response_body, created_at, expires_at
		FROM idempotency_keys
		WHERE key = $1
	`, key).Scan(
		&rec.Key,
		&rec.UserID,
		&rec.Endpoint,
		&rec.RequestHash,
		&rec.TransactionID,
		&rec.ResponseStatus,
		&bodyBytes,
		&rec.CreatedAt,
		&rec.ExpiresAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get idempotency key: %w", err)
	}
	rec.ResponseBody = bodyBytes
	return &rec, nil
}

// Save stores a completed idempotency key record inside the active transaction.
func (r *PgIdempotencyRepository) Save(ctx context.Context, rec *domain.IdempotencyRecord) error {
	err := r.txMgr.Conn(ctx).QueryRow(ctx, `
		INSERT INTO idempotency_keys (
			key, user_id, endpoint, request_hash, transaction_id, response_status, response_body
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at, expires_at
	`,
		rec.Key,
		rec.UserID,
		rec.Endpoint,
		rec.RequestHash,
		rec.TransactionID,
		rec.ResponseStatus,
		[]byte(rec.ResponseBody),
	).Scan(&rec.CreatedAt, &rec.ExpiresAt)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.NewError(domain.CodeIdempotencyPayloadDiffer, "idempotency key already committed", domain.ErrConflict)
		}
		return fmt.Errorf("save idempotency key: %w", err)
	}
	return nil
}
