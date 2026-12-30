package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TransactionRepository manages persistence of transactions and immutable double-entry ledger rows.
type TransactionRepository interface {
	Create(ctx context.Context, txRecord *domain.Transaction) error
	CreateLedgerEntry(ctx context.Context, entry *domain.LedgerEntry) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Transaction, error)
	List(ctx context.Context, filter domain.TransactionFilter) (domain.PaginatedResult[domain.Transaction], error)
	ListLedgerByAccount(ctx context.Context, accountID uuid.UUID, from, to *time.Time, pagination domain.PaginationParams) (domain.PaginatedResult[domain.LedgerEntry], error)
}

// PgTransactionRepository implements TransactionRepository using pgx and TxManager.
type PgTransactionRepository struct {
	txMgr database.TxManager
}

// NewTransactionRepository constructs a PgTransactionRepository.
func NewTransactionRepository(txMgr database.TxManager) *PgTransactionRepository {
	return &PgTransactionRepository{txMgr: txMgr}
}

// Create inserts a transaction header row, retrying reference_number generation on rare collision.
func (r *PgTransactionRepository) Create(ctx context.Context, txRecord *domain.Transaction) error {
	metadataBytes := []byte(`{}`)
	if len(txRecord.Metadata) > 0 {
		metadataBytes = []byte(txRecord.Metadata)
	}

	for attempt := 0; attempt < 5; attempt++ {
		if strings.TrimSpace(txRecord.ReferenceNumber) == "" || attempt > 0 {
			ref, err := GenerateTransactionReference()
			if err != nil {
				return err
			}
			txRecord.ReferenceNumber = ref
		}

		err := r.txMgr.Conn(ctx).QueryRow(ctx, `
			INSERT INTO transactions (
				reference_number, idempotency_key, type, status,
				source_account_id, destination_account_id, amount_minor,
				currency, description, initiated_by, metadata
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			RETURNING id, created_at
		`,
			txRecord.ReferenceNumber,
			txRecord.IdempotencyKey,
			string(txRecord.Type),
			string(txRecord.Status),
			txRecord.SourceAccountID,
			txRecord.DestinationAccountID,
			txRecord.AmountMinor,
			txRecord.Currency,
			txRecord.Description,
			txRecord.InitiatedBy,
			metadataBytes,
		).Scan(&txRecord.ID, &txRecord.CreatedAt)
		if err != nil {
			if isUniqueViolation(err) && attempt < 4 {
				// Distinguish idempotency_key uniqueness violation from reference_number collision.
				if strings.Contains(err.Error(), "idempotency_key") {
					return domain.NewError(domain.CodeConflict, "duplicate idempotency_key", domain.ErrConflict)
				}
				continue
			}
			return fmt.Errorf("insert transaction: %w", err)
		}

		txRecord.PopulateFormatted()
		return nil
	}
	return domain.NewError(domain.CodeConflict, "failed to generate unique transaction reference", domain.ErrConflict)
}

// CreateLedgerEntry inserts an immutable debit or credit ledger proof row.
func (r *PgTransactionRepository) CreateLedgerEntry(ctx context.Context, entry *domain.LedgerEntry) error {
	err := r.txMgr.Conn(ctx).QueryRow(ctx, `
		INSERT INTO ledger_entries (
			transaction_id, account_id, entry_type, amount_minor,
			currency, balance_before_minor, balance_after_minor
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at
	`,
		entry.TransactionID,
		entry.AccountID,
		string(entry.EntryType),
		entry.AmountMinor,
		entry.Currency,
		entry.BalanceBeforeMinor,
		entry.BalanceAfterMinor,
	).Scan(&entry.ID, &entry.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert ledger entry: %w", err)
	}
	entry.PopulateFormatted()
	return nil
}

// GetByID retrieves a transaction with joined source/destination account numbers and all ledger entries.
func (r *PgTransactionRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Transaction, error) {
	conn := r.txMgr.Conn(ctx)
	txRec, err := scanTransactionRow(conn.QueryRow(ctx, `
		SELECT
			t.id, t.reference_number, t.idempotency_key, t.type, t.status,
			t.source_account_id, COALESCE(sa.account_number, '') AS source_account_number,
			t.destination_account_id, COALESCE(da.account_number, '') AS destination_account_number,
			t.amount_minor, t.currency, t.description, t.initiated_by, t.metadata, t.created_at
		FROM transactions t
		LEFT JOIN accounts sa ON sa.id = t.source_account_id
		LEFT JOIN accounts da ON da.id = t.destination_account_id
		WHERE t.id = $1
	`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.NewError(domain.CodeNotFound, "transaction not found", domain.ErrNotFound)
		}
		return nil, fmt.Errorf("get transaction: %w", err)
	}

	rows, err := conn.Query(ctx, `
		SELECT
			le.id, le.transaction_id, t.reference_number, t.type, t.description,
			le.account_id, a.account_number, a.customer_id, le.entry_type,
			le.amount_minor, le.currency, le.balance_before_minor, le.balance_after_minor, le.created_at
		FROM ledger_entries le
		JOIN accounts a ON a.id = le.account_id
		JOIN transactions t ON t.id = le.transaction_id
		WHERE le.transaction_id = $1
		ORDER BY le.entry_type DESC, le.id ASC
	`, id)
	if err != nil {
		return nil, fmt.Errorf("query transaction ledger entries: %w", err)
	}
	defer rows.Close()

	entries := make([]domain.LedgerEntry, 0, 2)
	for rows.Next() {
		le, err := scanLedgerRow(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, *le)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ledger entries: %w", err)
	}

	txRec.LedgerEntries = entries
	txRec.PopulateFormatted()
	return txRec, nil
}

// List retrieves paginated transactions matching optional customer, account, type, status, date, and search filters.
func (r *PgTransactionRepository) List(ctx context.Context, filter domain.TransactionFilter) (domain.PaginatedResult[domain.Transaction], error) {
	var conditions []string
	var args []any
	argIdx := 1

	if filter.CustomerID != nil {
		conditions = append(conditions, fmt.Sprintf("(sa.customer_id = $%d OR da.customer_id = $%d)", argIdx, argIdx))
		args = append(args, *filter.CustomerID)
		argIdx++
	}
	if filter.AccountID != nil {
		conditions = append(conditions, fmt.Sprintf("(t.source_account_id = $%d OR t.destination_account_id = $%d)", argIdx, argIdx))
		args = append(args, *filter.AccountID)
		argIdx++
	}
	if filter.Type != nil {
		conditions = append(conditions, fmt.Sprintf("t.type = $%d", argIdx))
		args = append(args, string(*filter.Type))
		argIdx++
	}
	if filter.Status != nil {
		conditions = append(conditions, fmt.Sprintf("t.status = $%d", argIdx))
		args = append(args, string(*filter.Status))
		argIdx++
	}
	if filter.From != nil {
		conditions = append(conditions, fmt.Sprintf("t.created_at >= $%d", argIdx))
		args = append(args, *filter.From)
		argIdx++
	}
	if filter.To != nil {
		conditions = append(conditions, fmt.Sprintf("t.created_at <= $%d", argIdx))
		args = append(args, *filter.To)
		argIdx++
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		conditions = append(conditions, fmt.Sprintf(
			"(t.reference_number ILIKE $%d OR t.description ILIKE $%d OR COALESCE(sa.account_number, '') ILIKE $%d OR COALESCE(da.account_number, '') ILIKE $%d)",
			argIdx, argIdx, argIdx, argIdx,
		))
		args = append(args, "%"+s+"%")
		argIdx++
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	conn := r.txMgr.Conn(ctx)
	var totalCount int64
	countSQL := fmt.Sprintf(`
		SELECT COUNT(*)
		FROM transactions t
		LEFT JOIN accounts sa ON sa.id = t.source_account_id
		LEFT JOIN accounts da ON da.id = t.destination_account_id
		%s
	`, whereClause)
	if err := conn.QueryRow(ctx, countSQL, args...).Scan(&totalCount); err != nil {
		return domain.PaginatedResult[domain.Transaction]{}, fmt.Errorf("count transactions: %w", err)
	}

	page, pageSize, limit, offset := filter.Pagination.Normalize()
	listArgs := append(append([]any{}, args...), limit, offset)
	listSQL := fmt.Sprintf(`
		SELECT
			t.id, t.reference_number, t.idempotency_key, t.type, t.status,
			t.source_account_id, COALESCE(sa.account_number, '') AS source_account_number,
			t.destination_account_id, COALESCE(da.account_number, '') AS destination_account_number,
			t.amount_minor, t.currency, t.description, t.initiated_by, t.metadata, t.created_at
		FROM transactions t
		LEFT JOIN accounts sa ON sa.id = t.source_account_id
		LEFT JOIN accounts da ON da.id = t.destination_account_id
		%s
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIdx, argIdx+1)

	rows, err := conn.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return domain.PaginatedResult[domain.Transaction]{}, fmt.Errorf("list transactions: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Transaction, 0)
	for rows.Next() {
		txRec, err := scanTransactionRow(rows)
		if err != nil {
			return domain.PaginatedResult[domain.Transaction]{}, err
		}
		items = append(items, *txRec)
	}
	if err := rows.Err(); err != nil {
		return domain.PaginatedResult[domain.Transaction]{}, fmt.Errorf("iterate transaction rows: %w", err)
	}

	return domain.NewPaginatedResult(items, totalCount, page, pageSize), nil
}

// ListLedgerByAccount returns paginated immutable ledger entries for a specific bank account.
func (r *PgTransactionRepository) ListLedgerByAccount(
	ctx context.Context,
	accountID uuid.UUID,
	from, to *time.Time,
	pagination domain.PaginationParams,
) (domain.PaginatedResult[domain.LedgerEntry], error) {
	conditions := []string{"le.account_id = $1"}
	args := []any{accountID}
	argIdx := 2

	if from != nil {
		conditions = append(conditions, fmt.Sprintf("le.created_at >= $%d", argIdx))
		args = append(args, *from)
		argIdx++
	}
	if to != nil {
		conditions = append(conditions, fmt.Sprintf("le.created_at <= $%d", argIdx))
		args = append(args, *to)
		argIdx++
	}
	whereClause := "WHERE " + strings.Join(conditions, " AND ")

	conn := r.txMgr.Conn(ctx)
	var totalCount int64
	if err := conn.QueryRow(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM ledger_entries le %s`, whereClause), args...).Scan(&totalCount); err != nil {
		return domain.PaginatedResult[domain.LedgerEntry]{}, fmt.Errorf("count ledger entries: %w", err)
	}

	page, pageSize, limit, offset := pagination.Normalize()
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := conn.Query(ctx, fmt.Sprintf(`
		SELECT
			le.id, le.transaction_id, t.reference_number, t.type, t.description,
			le.account_id, a.account_number, a.customer_id, le.entry_type,
			le.amount_minor, le.currency, le.balance_before_minor, le.balance_after_minor, le.created_at
		FROM ledger_entries le
		JOIN accounts a ON a.id = le.account_id
		JOIN transactions t ON t.id = le.transaction_id
		%s
		ORDER BY le.created_at DESC, le.id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIdx, argIdx+1), listArgs...)
	if err != nil {
		return domain.PaginatedResult[domain.LedgerEntry]{}, fmt.Errorf("list ledger entries: %w", err)
	}
	defer rows.Close()

	items := make([]domain.LedgerEntry, 0)
	for rows.Next() {
		le, err := scanLedgerRow(rows)
		if err != nil {
			return domain.PaginatedResult[domain.LedgerEntry]{}, err
		}
		items = append(items, *le)
	}
	if err := rows.Err(); err != nil {
		return domain.PaginatedResult[domain.LedgerEntry]{}, fmt.Errorf("iterate ledger rows: %w", err)
	}

	return domain.NewPaginatedResult(items, totalCount, page, pageSize), nil
}

func scanTransactionRow(row pgx.Row) (*domain.Transaction, error) {
	var t domain.Transaction
	var typeStr, statusStr, currency string
	var metaBytes []byte
	err := row.Scan(
		&t.ID,
		&t.ReferenceNumber,
		&t.IdempotencyKey,
		&typeStr,
		&statusStr,
		&t.SourceAccountID,
		&t.SourceAccountNumber,
		&t.DestinationAccountID,
		&t.DestinationAccountNumber,
		&t.AmountMinor,
		&currency,
		&t.Description,
		&t.InitiatedBy,
		&metaBytes,
		&t.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	t.Type = domain.TransactionType(typeStr)
	t.Status = domain.TransactionStatus(statusStr)
	t.Currency = strings.TrimSpace(currency)
	if len(metaBytes) > 0 {
		t.Metadata = metaBytes
	}
	t.PopulateFormatted()
	return &t, nil
}

func scanLedgerRow(row pgx.Row) (*domain.LedgerEntry, error) {
	var le domain.LedgerEntry
	var txTypeStr, entryTypeStr, currency string
	err := row.Scan(
		&le.ID,
		&le.TransactionID,
		&le.ReferenceNumber,
		&txTypeStr,
		&le.Description,
		&le.AccountID,
		&le.AccountNumber,
		&le.CustomerID,
		&entryTypeStr,
		&le.AmountMinor,
		&currency,
		&le.BalanceBeforeMinor,
		&le.BalanceAfterMinor,
		&le.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	le.TransactionType = domain.TransactionType(txTypeStr)
	le.EntryType = domain.LedgerEntryType(entryTypeStr)
	le.Currency = strings.TrimSpace(currency)
	le.PopulateFormatted()
	return &le, nil
}

// GenerateTransactionReference generates a unique transaction reference (e.g., TXN-20261230-3F8A1C9E2B).
func GenerateTransactionReference() (string, error) {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate transaction reference entropy: %w", err)
	}
	return fmt.Sprintf("TXN-%s-%s", time.Now().UTC().Format("20060102"), strings.ToUpper(hex.EncodeToString(b[:]))), nil
}
