package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// txContextKey is an unexported zero-size struct used as a collision-proof context key.
type txContextKey struct{}

// TxManager coordinates PostgreSQL transaction boundaries and exposes the active DBTX executor.
type TxManager interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
	Conn(ctx context.Context) DBTX
}

// PgTxManager implements TxManager over a *pgxpool.Pool.
type PgTxManager struct {
	pool *pgxpool.Pool
}

// NewTxManager creates a PgTxManager backed by the supplied pgx connection pool.
func NewTxManager(pool *pgxpool.Pool) *PgTxManager {
	return &PgTxManager{pool: pool}
}

// Conn returns the active pgx.Tx from ctx when inside WithTx, or falls back to the connection pool.
func (m *PgTxManager) Conn(ctx context.Context) DBTX {
	if tx, ok := ctx.Value(txContextKey{}).(pgx.Tx); ok && tx != nil {
		return tx
	}
	return m.pool
}

// WithTx executes fn atomically inside a PostgreSQL ReadCommitted transaction.
// If ctx already carries an active transaction, fn joins that outer transaction so nested
// service calls commit or roll back as one atomic unit.
func (m *PgTxManager) WithTx(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	if existingTx, ok := ctx.Value(txContextKey{}).(pgx.Tx); ok && existingTx != nil {
		return fn(ctx)
	}

	tx, err := m.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	txCtx := context.WithValue(ctx, txContextKey{}, tx)
	if err = fn(txCtx); err != nil {
		return err
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		err = fmt.Errorf("commit transaction: %w", commitErr)
		return err
	}

	return nil
}
