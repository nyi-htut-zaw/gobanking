package domain

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Role represents a user's RBAC authorization level.
type Role string

const (
	RoleAdmin    Role = "ADMIN"
	RoleTeller   Role = "TELLER"
	RoleCustomer Role = "CUSTOMER"
)

// IsValid checks whether r is a supported banking role.
func (r Role) IsValid() bool {
	switch r {
	case RoleAdmin, RoleTeller, RoleCustomer:
		return true
	default:
		return false
	}
}

// Actor captures the authenticated principal executing an operation.
type Actor struct {
	UserID     uuid.UUID  `json:"user_id"`
	Email      string     `json:"email"`
	FullName   string     `json:"full_name"`
	Role       Role       `json:"role"`
	CustomerID *uuid.UUID `json:"customer_id,omitempty"`
}

// RequestMeta captures HTTP transport metadata propagated to audit trails.
type RequestMeta struct {
	RequestID string
	IPAddress string
	UserAgent string
}

type actorContextKey struct{}
type requestMetaContextKey struct{}

// WithActor attaches an authenticated Actor to ctx.
func WithActor(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorContextKey{}, actor)
}

// ActorFromContext extracts the authenticated Actor from ctx if present.
func ActorFromContext(ctx context.Context) (Actor, bool) {
	actor, ok := ctx.Value(actorContextKey{}).(Actor)
	return actor, ok
}

// WithRequestMeta attaches HTTP request metadata to ctx.
func WithRequestMeta(ctx context.Context, meta RequestMeta) context.Context {
	return context.WithValue(ctx, requestMetaContextKey{}, meta)
}

// RequestMetaFromContext extracts HTTP request metadata from ctx.
func RequestMetaFromContext(ctx context.Context) RequestMeta {
	if meta, ok := ctx.Value(requestMetaContextKey{}).(RequestMeta); ok {
		return meta
	}
	return RequestMeta{}
}

// PaginationParams standardizes page/page_size query inputs.
type PaginationParams struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

// Normalize clamps Page and PageSize to safe bounds and returns SQL LIMIT and OFFSET.
func (p PaginationParams) Normalize() (page int, pageSize int, limit int, offset int) {
	page = p.Page
	if page < 1 {
		page = 1
	}
	pageSize = p.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	limit = pageSize
	offset = (page - 1) * pageSize
	return page, pageSize, limit, offset
}

// PaginatedResult wraps a typed slice of items with total count metadata using Go generics.
type PaginatedResult[T any] struct {
	Items      []T   `json:"items"`
	TotalCount int64 `json:"total_count"`
	Page       int   `json:"page"`
	PageSize   int   `json:"page_size"`
	TotalPages int   `json:"total_pages"`
}

// NewPaginatedResult builds a PaginatedResult ensuring non-nil JSON arrays ([] instead of null).
func NewPaginatedResult[T any](items []T, totalCount int64, page, pageSize int) PaginatedResult[T] {
	if items == nil {
		items = make([]T, 0)
	}
	totalPages := 0
	if pageSize > 0 && totalCount > 0 {
		totalPages = int((totalCount + int64(pageSize) - 1) / int64(pageSize))
	}
	return PaginatedResult[T]{
		Items:      items,
		TotalCount: totalCount,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}
}

// Audit action constants.
const (
	AuditUserRegistered        = "USER_REGISTERED"
	AuditUserLoginSuccess      = "USER_LOGIN_SUCCESS"
	AuditUserLoginFailed       = "USER_LOGIN_FAILED"
	AuditUserCreated           = "USER_CREATED"
	AuditUserStatusChanged     = "USER_STATUS_CHANGED"
	AuditCustomerCreated       = "CUSTOMER_CREATED"
	AuditCustomerUpdated       = "CUSTOMER_UPDATED"
	AuditCustomerKYCUpdated    = "CUSTOMER_KYC_UPDATED"
	AuditAccountOpened         = "ACCOUNT_OPENED"
	AuditAccountStatusChanged  = "ACCOUNT_STATUS_CHANGED"
	AuditTransactionDeposit    = "TRANSACTION_DEPOSIT"
	AuditTransactionWithdrawal = "TRANSACTION_WITHDRAWAL"
	AuditTransactionTransfer   = "TRANSACTION_TRANSFER"
)

// Audited entity type constants.
const (
	EntityUser        = "USER"
	EntityCustomer    = "CUSTOMER"
	EntityAccount     = "ACCOUNT"
	EntityTransaction = "TRANSACTION"
)

// AuditLog represents an immutable row in audit_logs.
type AuditLog struct {
	ID          uuid.UUID       `json:"id"`
	ActorUserID *uuid.UUID      `json:"actor_user_id,omitempty"`
	ActorRole   *Role           `json:"actor_role,omitempty"`
	Action      string          `json:"action"`
	EntityType  string          `json:"entity_type"`
	EntityID    *uuid.UUID      `json:"entity_id,omitempty"`
	OldValues   json.RawMessage `json:"old_values,omitempty"`
	NewValues   json.RawMessage `json:"new_values,omitempty"`
	IPAddress   string          `json:"ip_address"`
	UserAgent   string          `json:"user_agent"`
	RequestID   string          `json:"request_id"`
	CreatedAt   time.Time       `json:"created_at"`
}

// AuditFilter defines query predicates for listing audit trails.
type AuditFilter struct {
	ActorUserID *uuid.UUID
	EntityType  string
	EntityID    *uuid.UUID
	Action      string
	From        *time.Time
	To          *time.Time
	Pagination  PaginationParams
}
