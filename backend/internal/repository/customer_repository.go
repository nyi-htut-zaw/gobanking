package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// CustomerRepository defines persistence operations for banking customers.
type CustomerRepository interface {
	Create(ctx context.Context, customer *domain.Customer) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Customer, error)
	GetByUserID(ctx context.Context, userID uuid.UUID) (*domain.Customer, error)
	GetByCustomerNumber(ctx context.Context, customerNumber string) (*domain.Customer, error)
	Update(ctx context.Context, customer *domain.Customer) error
	UpdateKYCStatus(ctx context.Context, id uuid.UUID, kycStatus domain.KYCStatus) (*domain.Customer, error)
	List(ctx context.Context, filter domain.CustomerFilter) (domain.PaginatedResult[domain.Customer], error)
}

// PgCustomerRepository implements CustomerRepository using pgx and TxManager.
type PgCustomerRepository struct {
	txMgr database.TxManager
}

// NewCustomerRepository constructs a PgCustomerRepository.
func NewCustomerRepository(txMgr database.TxManager) *PgCustomerRepository {
	return &PgCustomerRepository{txMgr: txMgr}
}

// Create inserts a new customer profile row.
func (r *PgCustomerRepository) Create(ctx context.Context, customer *domain.Customer) error {
	if strings.TrimSpace(customer.CustomerNumber) == "" {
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
			return domain.NewError(domain.CodeConflict, "customer with this email, user_id, or customer_number already exists", domain.ErrConflict)
		}
		return fmt.Errorf("insert customer: %w", err)
	}
	return nil
}

// GetByID retrieves a customer profile by UUID.
func (r *PgCustomerRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Customer, error) {
	return r.scanCustomer(r.txMgr.Conn(ctx).QueryRow(ctx, `
		SELECT
			id, user_id, customer_number, first_name, last_name, email,
			phone, date_of_birth, address, kyc_status, status, created_by,
			created_at, updated_at
		FROM customers
		WHERE id = $1
	`, id))
}

// GetByUserID retrieves the customer profile linked to an authenticated user UUID.
func (r *PgCustomerRepository) GetByUserID(ctx context.Context, userID uuid.UUID) (*domain.Customer, error) {
	return r.scanCustomer(r.txMgr.Conn(ctx).QueryRow(ctx, `
		SELECT
			id, user_id, customer_number, first_name, last_name, email,
			phone, date_of_birth, address, kyc_status, status, created_by,
			created_at, updated_at
		FROM customers
		WHERE user_id = $1
	`, userID))
}

// GetByCustomerNumber retrieves a customer profile by human-readable customer_number.
func (r *PgCustomerRepository) GetByCustomerNumber(ctx context.Context, customerNumber string) (*domain.Customer, error) {
	norm := strings.ToUpper(strings.TrimSpace(customerNumber))
	return r.scanCustomer(r.txMgr.Conn(ctx).QueryRow(ctx, `
		SELECT
			id, user_id, customer_number, first_name, last_name, email,
			phone, date_of_birth, address, kyc_status, status, created_by,
			created_at, updated_at
		FROM customers
		WHERE customer_number = $1
	`, norm))
}

// Update modifies mutable customer fields and refreshes updated_at.
func (r *PgCustomerRepository) Update(ctx context.Context, customer *domain.Customer) error {
	customer.Email = strings.ToLower(strings.TrimSpace(customer.Email))
	err := r.txMgr.Conn(ctx).QueryRow(ctx, `
		UPDATE customers
		SET
			first_name    = $2,
			last_name     = $3,
			email         = $4,
			phone         = $5,
			date_of_birth = $6,
			address       = $7,
			status        = $8
		WHERE id = $1
		RETURNING updated_at
	`,
		customer.ID,
		customer.FirstName,
		customer.LastName,
		customer.Email,
		customer.Phone,
		customer.DateOfBirth,
		customer.Address,
		string(customer.Status),
	).Scan(&customer.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(domain.CodeNotFound, "customer not found", domain.ErrNotFound)
		}
		if isUniqueViolation(err) {
			return domain.NewError(domain.CodeConflict, "email is already associated with another customer", domain.ErrConflict)
		}
		return fmt.Errorf("update customer: %w", err)
	}
	return nil
}

// UpdateKYCStatus updates only the customer's KYC verification status and returns the updated profile.
func (r *PgCustomerRepository) UpdateKYCStatus(ctx context.Context, id uuid.UUID, kycStatus domain.KYCStatus) (*domain.Customer, error) {
	tag, err := r.txMgr.Conn(ctx).Exec(ctx, `
		UPDATE customers SET kyc_status = $2 WHERE id = $1
	`, id, string(kycStatus))
	if err != nil {
		return nil, fmt.Errorf("update customer kyc_status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.NewError(domain.CodeNotFound, "customer not found", domain.ErrNotFound)
	}
	return r.GetByID(ctx, id)
}

// List retrieves paginated customers matching optional KYC, status, and text search predicates.
func (r *PgCustomerRepository) List(ctx context.Context, filter domain.CustomerFilter) (domain.PaginatedResult[domain.Customer], error) {
	var conditions []string
	var args []any
	argIdx := 1

	if filter.KYCStatus != nil {
		conditions = append(conditions, fmt.Sprintf("kyc_status = $%d", argIdx))
		args = append(args, string(*filter.KYCStatus))
		argIdx++
	}
	if filter.Status != nil {
		conditions = append(conditions, fmt.Sprintf("status = $%d", argIdx))
		args = append(args, string(*filter.Status))
		argIdx++
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		conditions = append(conditions, fmt.Sprintf(
			"(customer_number ILIKE $%d OR first_name ILIKE $%d OR last_name ILIKE $%d OR email ILIKE $%d OR phone ILIKE $%d)",
			argIdx, argIdx, argIdx, argIdx, argIdx,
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
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM customers %s", whereClause)
	if err := conn.QueryRow(ctx, countSQL, args...).Scan(&totalCount); err != nil {
		return domain.PaginatedResult[domain.Customer]{}, fmt.Errorf("count customers: %w", err)
	}

	page, pageSize, limit, offset := filter.Pagination.Normalize()
	listArgs := append(append([]any{}, args...), limit, offset)
	listSQL := fmt.Sprintf(`
		SELECT
			id, user_id, customer_number, first_name, last_name, email,
			phone, date_of_birth, address, kyc_status, status, created_by,
			created_at, updated_at
		FROM customers
		%s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, argIdx, argIdx+1)

	rows, err := conn.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return domain.PaginatedResult[domain.Customer]{}, fmt.Errorf("list customers: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Customer, 0)
	for rows.Next() {
		c, err := scanCustomerRow(rows)
		if err != nil {
			return domain.PaginatedResult[domain.Customer]{}, err
		}
		items = append(items, *c)
	}
	if err := rows.Err(); err != nil {
		return domain.PaginatedResult[domain.Customer]{}, fmt.Errorf("iterate customer rows: %w", err)
	}

	return domain.NewPaginatedResult(items, totalCount, page, pageSize), nil
}

func (r *PgCustomerRepository) scanCustomer(row pgx.Row) (*domain.Customer, error) {
	c, err := scanCustomerRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.NewError(domain.CodeNotFound, "customer not found", domain.ErrNotFound)
		}
		return nil, err
	}
	return c, nil
}

func scanCustomerRow(row pgx.Row) (*domain.Customer, error) {
	var c domain.Customer
	var kycStr, statusStr string
	err := row.Scan(
		&c.ID,
		&c.UserID,
		&c.CustomerNumber,
		&c.FirstName,
		&c.LastName,
		&c.Email,
		&c.Phone,
		&c.DateOfBirth,
		&c.Address,
		&kycStr,
		&statusStr,
		&c.CreatedBy,
		&c.CreatedAt,
		&c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	c.KYCStatus = domain.KYCStatus(kycStr)
	c.Status = domain.CustomerStatus(statusStr)
	return &c, nil
}
