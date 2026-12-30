package domain

import (
	"time"

	"github.com/google/uuid"
)

// User represents an authenticated principal in the users table.
type User struct {
	ID           uuid.UUID  `json:"id"`
	Email        string     `json:"email"`
	PasswordHash string     `json:"-"`
	FullName     string     `json:"full_name"`
	Role         Role       `json:"role"`
	IsActive     bool       `json:"is_active"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
	CustomerID   *uuid.UUID `json:"customer_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// UserFilter defines filtering options for administrative user queries.
type UserFilter struct {
	Role       *Role
	IsActive   *bool
	Search     string
	Pagination PaginationParams
}

// KYCStatus represents customer identity verification state.
type KYCStatus string

const (
	KYCPending  KYCStatus = "PENDING"
	KYCVerified KYCStatus = "VERIFIED"
	KYCRejected KYCStatus = "REJECTED"
)

// IsValid checks whether s is a valid KYCStatus.
func (s KYCStatus) IsValid() bool {
	switch s {
	case KYCPending, KYCVerified, KYCRejected:
		return true
	default:
		return false
	}
}

// CustomerStatus represents operational state of a customer profile.
type CustomerStatus string

const (
	CustomerStatusActive    CustomerStatus = "ACTIVE"
	CustomerStatusSuspended CustomerStatus = "SUSPENDED"
	CustomerStatusClosed    CustomerStatus = "CLOSED"
)

// IsValid checks whether s is a valid CustomerStatus.
func (s CustomerStatus) IsValid() bool {
	switch s {
	case CustomerStatusActive, CustomerStatusSuspended, CustomerStatusClosed:
		return true
	default:
		return false
	}
}

// Customer represents a banking customer profile in the customers table.
type Customer struct {
	ID             uuid.UUID      `json:"id"`
	UserID         *uuid.UUID     `json:"user_id,omitempty"`
	CustomerNumber string         `json:"customer_number"`
	FirstName      string         `json:"first_name"`
	LastName       string         `json:"last_name"`
	Email          string         `json:"email"`
	Phone          string         `json:"phone"`
	DateOfBirth    *time.Time     `json:"date_of_birth,omitempty"`
	Address        string         `json:"address"`
	KYCStatus      KYCStatus      `json:"kyc_status"`
	Status         CustomerStatus `json:"status"`
	CreatedBy      *uuid.UUID     `json:"created_by,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}
