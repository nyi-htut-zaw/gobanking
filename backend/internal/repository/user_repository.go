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
	"github.com/jackc/pgx/v5/pgconn"
)

// UserRepository defines persistence operations for User accounts.
type UserRepository interface {
	Create(ctx context.Context, user *domain.User) error
	CreateLinkedCustomer(ctx context.Context, customer *domain.Customer) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
	UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error
	UpdateStatus(ctx context.Context, id uuid.UUID, isActive bool) (*domain.User, error)
	List(ctx context.Context, filter domain.UserFilter) (domain.PaginatedResult[domain.User], error)
}

// PgUserRepository implements UserRepository backed by PostgreSQL.
type PgUserRepository struct {
	txMgr database.TxManager
}

// NewUserRepository constructs a PgUserRepository.
func NewUserRepository(txMgr database.TxManager) *PgUserRepository {
	return &PgUserRepository{txMgr: txMgr}
}

// Create inserts a new user record, mapping unique email conflicts to domain.ErrConflict.
func (r *PgUserRepository) Create(ctx context.Context, user *domain.User) error {
	user.Email = strings.ToLower(strings.TrimSpace(user.Email))
	err := r.txMgr.Conn(ctx).QueryRow(ctx, `
		INSERT INTO users (email, password_hash, full_name, role, is_active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at
	`,
		user.Email,
		user.PasswordHash,
		user.FullName,
		string(user.Role),
		user.IsActive,
	).Scan(&user.ID, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.NewError(domain.CodeConflict, "an account with this email already exists", domain.ErrConflict)
		}
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

// CreateLinkedCustomer inserts a customer profile linked to a newly registered CUSTOMER user.
func (r *PgUserRepository) CreateLinkedCustomer(ctx context.Context, customer *domain.Customer) error {
	if customer.CustomerNumber == "" {
		num, err := GenerateCustomerNumber()
		if err != nil {
			return err
		}
		customer.CustomerNumber = num
	}
	customer.Email = strings.ToLower(strings.TrimSpace(customer.Email))

	err := r.txMgr.Conn(ctx).QueryRow(ctx, `
		INSERT INTO customers (
			user_id, customer_number, first_name, last_name, email,
			phone, date_of_birth, address, kyc_status, status, created_by
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id, created_at, updated_at
	`,
		customer.UserID,
		customer.CustomerNumber,
		customer.FirstName,
		customer.LastName,
		customer.Email,
		customer.Phone,
		customer.DateOfBirth,
		customer.Address,
		string(customer.KYCStatus),
		string(customer.Status),
		customer.CreatedBy,
	).Scan(&customer.ID, &customer.CreatedAt, &customer.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.NewError(domain.CodeConflict, "customer profile with this email already exists", domain.ErrConflict)
		}
		return fmt.Errorf("insert linked customer: %w", err)
	}
	return nil
}

// GetByID fetches a user by primary key along with any linked customer_id.
func (r *PgUserRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return r.scanUser(r.txMgr.Conn(ctx).QueryRow(ctx, `
		SELECT
			u.id, u.email, u.password_hash, u.full_name, u.role,
			u.is_active, u.last_login_at, c.id AS customer_id,
			u.created_at, u.updated_at
		FROM users u
		LEFT JOIN customers c ON c.user_id = u.id
		WHERE u.id = $1
	`, id))
}

// GetByEmail fetches a user by normalized email address along with any linked customer_id.
func (r *PgUserRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	return r.scanUser(r.txMgr.Conn(ctx).QueryRow(ctx, `
		SELECT
			u.id, u.email, u.password_hash, u.full_name, u.role,
			u.is_active, u.last_login_at, c.id AS customer_id,
			u.created_at, u.updated_at
		FROM users u
		LEFT JOIN customers c ON c.user_id = u.id
		WHERE u.email = $1
	`, norm))
}

// UpdateLastLogin updates the user's last_login_at timestamp.
func (r *PgUserRepository) UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error {
	tag, err := r.txMgr.Conn(ctx).Exec(ctx, `
		UPDATE users SET last_login_at = $2 WHERE id = $1
	`, id, at)
	if err != nil {
		return fmt.Errorf("update last_login_at: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.NewError(domain.CodeNotFound, "user not found", domain.ErrNotFound)
	}
	return nil
}

// UpdateStatus toggles is_active on a user and returns the updated record.
func (r *PgUserRepository) UpdateStatus(ctx context.Context, id uuid.UUID, isActive bool) (*domain.User, error) {
	tag, err := r.txMgr.Conn(ctx).Exec(ctx, `
		UPDATE users SET is_active = $2 WHERE id = $1
	`, id, isActive)
	if err != nil {
		return nil, fmt.Errorf("update user status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.NewError(domain.CodeNotFound, "user not found", domain.ErrNotFound)
	}
	return r.GetByID(ctx, id)
}

// List queries paginated users with optional role, active status, and search filters.
func (r *PgUserRepository) List(ctx context.Context, filter domain.UserFilter) (domain.PaginatedResult[domain.User], error) {
	var conditions []string
	var args []any
	argIdx := 1

	if filter.Role != nil {
		conditions = append(conditions, fmt.Sprintf("u.role = $%d", argIdx))
		args = append(args, string(*filter.Role))
		argIdx++
	}
	if filter.IsActive != nil {
		conditions = append(conditions, fmt.Sprintf("u.is_active = $%d", argIdx))
		args = append(args, *filter.IsActive)
		argIdx++
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		conditions = append(conditions, fmt.Sprintf("(u.email ILIKE $%d OR u.full_name ILIKE $%d)", argIdx, argIdx))
		args = append(args, "%"+s+"%")
		argIdx++
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	conn := r.txMgr.Conn(ctx)
	var totalCount int64
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM users u %s", whereClause)
	if err := conn.QueryRow(ctx, countSQL, args...).Scan(&totalCount); err != nil {
		return domain.PaginatedResult[domain.User]{}, fmt.Errorf("count users: %w", err)
	}

	page, pageSize, limit, offset := filter.Pagination.Normalize()
	listArgs := append(append([]any{}, args...), limit, offset)
	listSQL := fmt.Sprintf(`
		SELECT
			u.id, u.email, u.password_hash, u.full_name, u.role,
			u.is_active, u.last_login_at, c.id AS customer_id,
			u.created_at, u.updated_at
		FROM users u
		LEFT JOIN customers c ON c.user_id = u.id
		%s
		ORDER BY u.created_at DESC, u.id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIdx, argIdx+1)

	rows, err := conn.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return domain.PaginatedResult[domain.User]{}, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	items := make([]domain.User, 0)
	for rows.Next() {
		var u domain.User
		var roleStr string
		if err := rows.Scan(
			&u.ID,
			&u.Email,
			&u.PasswordHash,
			&u.FullName,
			&roleStr,
			&u.IsActive,
			&u.LastLoginAt,
			&u.CustomerID,
			&u.CreatedAt,
			&u.UpdatedAt,
		); err != nil {
			return domain.PaginatedResult[domain.User]{}, fmt.Errorf("scan user row: %w", err)
		}
		u.Role = domain.Role(roleStr)
		items = append(items, u)
	}
	if err := rows.Err(); err != nil {
		return domain.PaginatedResult[domain.User]{}, fmt.Errorf("iterate user rows: %w", err)
	}

	return domain.NewPaginatedResult(items, totalCount, page, pageSize), nil
}

func (r *PgUserRepository) scanUser(row pgx.Row) (*domain.User, error) {
	var u domain.User
	var roleStr string
	err := row.Scan(
		&u.ID,
		&u.Email,
		&u.PasswordHash,
		&u.FullName,
		&roleStr,
		&u.IsActive,
		&u.LastLoginAt,
		&u.CustomerID,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.NewError(domain.CodeNotFound, "user not found", domain.ErrNotFound)
		}
		return nil, fmt.Errorf("scan user: %w", err)
	}
	u.Role = domain.Role(roleStr)
	return &u, nil
}

// GenerateCustomerNumber produces a collision-resistant human-readable customer identifier (e.g., CUST-2026-8F4A9C1B).
func GenerateCustomerNumber() (string, error) {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate customer number entropy: %w", err)
	}
	return fmt.Sprintf("CUST-%d-%s", time.Now().UTC().Year(), strings.ToUpper(hex.EncodeToString(b[:]))), nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
