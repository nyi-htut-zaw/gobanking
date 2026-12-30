package repository

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// AccountRepository defines PostgreSQL operations and row-level locking for bank accounts.
type AccountRepository interface {
	Create(ctx context.Context, account *domain.Account) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Account, error)
	GetByAccountNumber(ctx context.Context, accountNumber string) (*domain.Account, error)
	GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Account, error)
	LockPairForUpdate(ctx context.Context, idA, idB uuid.UUID) (map[uuid.UUID]*domain.Account, error)
	UpdateBalance(ctx context.Context, id uuid.UUID, newBalanceMinor int64) (*domain.Account, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status domain.AccountStatus, closedAt *time.Time) (*domain.Account, error)
	GetBalanceSummary(ctx context.Context, id uuid.UUID) (*domain.AccountBalanceSummary, error)
	List(ctx context.Context, filter domain.AccountFilter) (domain.PaginatedResult[domain.Account], error)
}

// PgAccountRepository implements AccountRepository over pgx and TxManager.
type PgAccountRepository struct {
	txMgr database.TxManager
}

// NewAccountRepository constructs a PgAccountRepository.
func NewAccountRepository(txMgr database.TxManager) *PgAccountRepository {
	return &PgAccountRepository{txMgr: txMgr}
}

const accountSelectColumns = `
	a.id, a.customer_id,
	COALESCE(c.first_name || ' ' || c.last_name, '') AS customer_name,
	COALESCE(c.customer_number, '') AS customer_number,
	a.account_number, a.account_type, a.currency,
	a.balance_minor, a.status, a.version, a.opened_by,
	a.created_at, a.updated_at, a.closed_at
`

// Create inserts a new zero-balance account, retrying account number generation if a unique collision occurs.
func (r *PgAccountRepository) Create(ctx context.Context, account *domain.Account) error {
	for attempt := 0; attempt < 5; attempt++ {
		if strings.TrimSpace(account.AccountNumber) == "" || attempt > 0 {
			num, err := GenerateAccountNumber()
			if err != nil {
				return err
			}
			account.AccountNumber = num
		}

		err := r.txMgr.Conn(ctx).QueryRow(ctx, `
			INSERT INTO accounts (
				customer_id, account_number, account_type, currency,
				balance_minor, status, opened_by
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, version, created_at, updated_at
		`,
			account.CustomerID,
			account.AccountNumber,
			string(account.AccountType),
			account.Currency,
			account.BalanceMinor,
			string(account.Status),
			account.OpenedBy,
		).Scan(&account.ID, &account.Version, &account.CreatedAt, &account.UpdatedAt)
		if err != nil {
			if isUniqueViolation(err) {
				continue
			}
			return fmt.Errorf("insert account: %w", err)
		}

		account.PopulateFormatted()
		return nil
	}
	return domain.NewError(domain.CodeConflict, "unable to allocate unique account number", domain.ErrConflict)
}

// GetByID fetches an account with joined customer metadata.
func (r *PgAccountRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	return r.scanSingleAccount(r.txMgr.Conn(ctx).QueryRow(ctx, fmt.Sprintf(`
		SELECT %s
		FROM accounts a
		JOIN customers c ON c.id = a.customer_id
		WHERE a.id = $1
	`, accountSelectColumns), id))
}

// GetByAccountNumber fetches an account by normalized account_number.
func (r *PgAccountRepository) GetByAccountNumber(ctx context.Context, accountNumber string) (*domain.Account, error) {
	norm := strings.ToUpper(strings.TrimSpace(accountNumber))
	return r.scanSingleAccount(r.txMgr.Conn(ctx).QueryRow(ctx, fmt.Sprintf(`
		SELECT %s
		FROM accounts a
		JOIN customers c ON c.id = a.customer_id
		WHERE a.account_number = $1
	`, accountSelectColumns), norm))
}

// GetByIDForUpdate acquires an exclusive PostgreSQL row lock (FOR UPDATE OF a) on the target account.
func (r *PgAccountRepository) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Account, error) {
	return r.scanSingleAccount(r.txMgr.Conn(ctx).QueryRow(ctx, fmt.Sprintf(`
		SELECT %s
		FROM accounts a
		JOIN customers c ON c.id = a.customer_id
		WHERE a.id = $1
		FOR UPDATE OF a
	`, accountSelectColumns), id))
}

// LockPairForUpdate locks two distinct accounts in deterministic ascending UUID order (ORDER BY a.id ASC FOR UPDATE OF a)
// to prevent AB-BA deadlocks under concurrent bidirectional transfers.
func (r *PgAccountRepository) LockPairForUpdate(ctx context.Context, idA, idB uuid.UUID) (map[uuid.UUID]*domain.Account, error) {
	rows, err := r.txMgr.Conn(ctx).Query(ctx, fmt.Sprintf(`
		SELECT %s
		FROM accounts a
		JOIN customers c ON c.id = a.customer_id
		WHERE a.id IN ($1, $2)
		ORDER BY a.id ASC
		FOR UPDATE OF a
	`, accountSelectColumns), idA, idB)
	if err != nil {
		return nil, fmt.Errorf("lock account pair: %w", err)
	}
	defer rows.Close()

	locked := make(map[uuid.UUID]*domain.Account, 2)
	for rows.Next() {
		acct, err := scanAccountRow(rows)
		if err != nil {
			return nil, err
		}
		locked[acct.ID] = acct
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate locked accounts: %w", err)
	}

	if _, ok := locked[idA]; !ok {
		return nil, domain.NewError(domain.CodeNotFound, "source account not found", domain.ErrNotFound)
	}
	if _, ok := locked[idB]; !ok {
		return nil, domain.NewError(domain.CodeNotFound, "destination account not found", domain.ErrNotFound)
	}
	return locked, nil
}

// UpdateBalance atomically updates balance_minor and increments version inside an active transaction.
func (r *PgAccountRepository) UpdateBalance(ctx context.Context, id uuid.UUID, newBalanceMinor int64) (*domain.Account, error) {
	tag, err := r.txMgr.Conn(ctx).Exec(ctx, `
		UPDATE accounts
		SET balance_minor = $2, version = version + 1
		WHERE id = $1
	`, id, newBalanceMinor)
	if err != nil {
		return nil, fmt.Errorf("update account balance: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.NewError(domain.CodeNotFound, "account not found", domain.ErrNotFound)
	}
	return r.GetByID(ctx, id)
}

// UpdateStatus updates an account's operational status, closed_at timestamp, and version.
func (r *PgAccountRepository) UpdateStatus(ctx context.Context, id uuid.UUID, status domain.AccountStatus, closedAt *time.Time) (*domain.Account, error) {
	tag, err := r.txMgr.Conn(ctx).Exec(ctx, `
		UPDATE accounts
		SET status = $2, closed_at = $3, version = version + 1
		WHERE id = $1
	`, id, string(status), closedAt)
	if err != nil {
		return nil, fmt.Errorf("update account status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.NewError(domain.CodeNotFound, "account not found", domain.ErrNotFound)
	}
	return r.GetByID(ctx, id)
}

// GetBalanceSummary reconciles accounts.balance_minor against aggregated CREDIT and DEBIT ledger_entries.
func (r *PgAccountRepository) GetBalanceSummary(ctx context.Context, id uuid.UUID) (*domain.AccountBalanceSummary, error) {
	var summary domain.AccountBalanceSummary
	var typeStr, statusStr, currency string

	err := r.txMgr.Conn(ctx).QueryRow(ctx, `
		SELECT
			a.id,
			a.account_number,
			a.account_type,
			a.status,
			a.currency,
			a.balance_minor,
			COALESCE(SUM(CASE WHEN le.entry_type = 'CREDIT' THEN le.amount_minor ELSE 0 END), 0) AS total_credits_minor,
			COALESCE(SUM(CASE WHEN le.entry_type = 'DEBIT'  THEN le.amount_minor ELSE 0 END), 0) AS total_debits_minor,
			COUNT(le.id) AS ledger_entry_count,
			NOW() AS as_of
		FROM accounts a
		LEFT JOIN ledger_entries le ON le.account_id = a.id
		WHERE a.id = $1
		GROUP BY a.id, a.account_number, a.account_type, a.status, a.currency, a.balance_minor
	`, id).Scan(
		&summary.AccountID,
		&summary.AccountNumber,
		&typeStr,
		&statusStr,
		&currency,
		&summary.BalanceMinor,
		&summary.TotalCreditsMinor,
		&summary.TotalDebitsMinor,
		&summary.LedgerEntryCount,
		&summary.AsOf,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.NewError(domain.CodeNotFound, "account not found", domain.ErrNotFound)
		}
		return nil, fmt.Errorf("get balance summary: %w", err)
	}

	summary.AccountType = domain.AccountType(typeStr)
	summary.Status = domain.AccountStatus(statusStr)
	summary.Currency = strings.TrimSpace(currency)
	summary.PopulateFormatted()
	return &summary, nil
}

// List retrieves paginated bank accounts matching optional customer, type, status, currency, and search filters.
func (r *PgAccountRepository) List(ctx context.Context, filter domain.AccountFilter) (domain.PaginatedResult[domain.Account], error) {
	var conditions []string
	var args []any
	argIdx := 1

	if filter.CustomerID != nil {
		conditions = append(conditions, fmt.Sprintf("a.customer_id = $%d", argIdx))
		args = append(args, *filter.CustomerID)
		argIdx++
	}
	if filter.AccountType != nil {
		conditions = append(conditions, fmt.Sprintf("a.account_type = $%d", argIdx))
		args = append(args, string(*filter.AccountType))
		argIdx++
	}
	if filter.Status != nil {
		conditions = append(conditions, fmt.Sprintf("a.status = $%d", argIdx))
		args = append(args, string(*filter.Status))
		argIdx++
	}
	if cur := strings.ToUpper(strings.TrimSpace(filter.Currency)); cur != "" {
		conditions = append(conditions, fmt.Sprintf("a.currency = $%d", argIdx))
		args = append(args, cur)
		argIdx++
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		conditions = append(conditions, fmt.Sprintf(
			"(a.account_number ILIKE $%d OR c.customer_number ILIKE $%d OR (c.first_name || ' ' || c.last_name) ILIKE $%d)",
			argIdx, argIdx, argIdx,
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
		FROM accounts a
		JOIN customers c ON c.id = a.customer_id
		%s
	`, whereClause)
	if err := conn.QueryRow(ctx, countSQL, args...).Scan(&totalCount); err != nil {
		return domain.PaginatedResult[domain.Account]{}, fmt.Errorf("count accounts: %w", err)
	}

	page, pageSize, limit, offset := filter.Pagination.Normalize()
	listArgs := append(append([]any{}, args...), limit, offset)
	listSQL := fmt.Sprintf(`
		SELECT %s
		FROM accounts a
		JOIN customers c ON c.id = a.customer_id
		%s
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT $%d OFFSET $%d
	`, accountSelectColumns, whereClause, argIdx, argIdx+1)

	rows, err := conn.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return domain.PaginatedResult[domain.Account]{}, fmt.Errorf("list accounts: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Account, 0)
	for rows.Next() {
		acct, err := scanAccountRow(rows)
		if err != nil {
			return domain.PaginatedResult[domain.Account]{}, err
		}
		items = append(items, *acct)
	}
	if err := rows.Err(); err != nil {
		return domain.PaginatedResult[domain.Account]{}, fmt.Errorf("iterate account rows: %w", err)
	}

	return domain.NewPaginatedResult(items, totalCount, page, pageSize), nil
}

func (r *PgAccountRepository) scanSingleAccount(row pgx.Row) (*domain.Account, error) {
	acct, err := scanAccountRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.NewError(domain.CodeNotFound, "account not found", domain.ErrNotFound)
		}
		return nil, fmt.Errorf("scan account: %w", err)
	}
	return acct, nil
}

func scanAccountRow(row pgx.Row) (*domain.Account, error) {
	var a domain.Account
	var typeStr, statusStr, currency string
	err := row.Scan(
		&a.ID,
		&a.CustomerID,
		&a.CustomerName,
		&a.CustomerNumber,
		&a.AccountNumber,
		&typeStr,
		&currency,
		&a.BalanceMinor,
		&statusStr,
		&a.Version,
		&a.OpenedBy,
		&a.CreatedAt,
		&a.UpdatedAt,
		&a.ClosedAt,
	)
	if err != nil {
		return nil, err
	}
	a.AccountType = domain.AccountType(typeStr)
	a.Status = domain.AccountStatus(statusStr)
	a.Currency = strings.TrimSpace(currency)
	a.PopulateFormatted()
	return &a, nil
}

// GenerateAccountNumber produces a 12-digit cryptographically random banking account number (e.g., BK-482910374625).
func GenerateAccountNumber() (string, error) {
	max := big.NewInt(1_000_000_000_000)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", fmt.Errorf("generate account number entropy: %w", err)
	}
	return fmt.Sprintf("BK-%012d", n.Int64()), nil
}
