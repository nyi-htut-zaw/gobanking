package domain

import (
	"errors"
	"fmt"
)

// ErrorCode identifies machine-readable domain failure categories mapped by HTTP handlers.
type ErrorCode string

const (
	CodeValidation               ErrorCode = "VALIDATION_ERROR"
	CodeUnauthorized             ErrorCode = "UNAUTHORIZED"
	CodeForbidden                ErrorCode = "FORBIDDEN"
	CodeNotFound                 ErrorCode = "NOT_FOUND"
	CodeConflict                 ErrorCode = "CONFLICT"
	CodeInsufficientFunds        ErrorCode = "INSUFFICIENT_FUNDS"
	CodeAccountFrozen            ErrorCode = "ACCOUNT_FROZEN"
	CodeAccountClosed            ErrorCode = "ACCOUNT_CLOSED"
	CodeAccountInactive          ErrorCode = "ACCOUNT_INACTIVE"
	CodeAccountNonZeroBalance    ErrorCode = "ACCOUNT_NON_ZERO_BALANCE"
	CodeCurrencyMismatch         ErrorCode = "CURRENCY_MISMATCH"
	CodeSameAccountTransfer      ErrorCode = "SAME_ACCOUNT_TRANSFER"
	CodeIdempotencyKeyRequired   ErrorCode = "IDEMPOTENCY_KEY_REQUIRED"
	CodeIdempotencyPayloadDiffer ErrorCode = "IDEMPOTENCY_KEY_PAYLOAD_MISMATCH"
	CodeKYCRequired              ErrorCode = "KYC_VERIFICATION_REQUIRED"
	CodeCustomerInactive         ErrorCode = "CUSTOMER_INACTIVE"
	CodeInternal                 ErrorCode = "INTERNAL_ERROR"
)

// Sentinel errors for errors.Is matching across service and handler layers.
var (
	ErrNotFound                 = errors.New("resource not found")
	ErrUnauthorized             = errors.New("authentication required")
	ErrForbidden                = errors.New("insufficient permissions")
	ErrConflict                 = errors.New("resource conflict")
	ErrValidation               = errors.New("validation failed")
	ErrInsufficientFunds        = errors.New("insufficient account balance")
	ErrAccountFrozen            = errors.New("account is frozen")
	ErrAccountClosed            = errors.New("account is closed")
	ErrAccountNonZeroBalance    = errors.New("account balance must be zero before closing")
	ErrCurrencyMismatch         = errors.New("account currencies must match")
	ErrSameAccountTransfer      = errors.New("source and destination accounts must differ")
	ErrIdempotencyKeyRequired   = errors.New("idempotency key is required")
	ErrIdempotencyPayloadDiffer = errors.New("idempotency key reused with different request payload")
	ErrKYCRequired              = errors.New("customer KYC status must be VERIFIED")
)

// AppError wraps a domain error code, client-safe message, optional field details, and underlying cause.
type AppError struct {
	Code    ErrorCode      `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
	Err     error          `json:"-"`
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s (%v)", e.Code, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unwrap supports errors.Is and errors.As traversal through the wrapped error chain.
func (e *AppError) Unwrap() error {
	return e.Err
}

// NewError creates a structured AppError wrapping a sentinel or underlying cause.
func NewError(code ErrorCode, message string, cause error) *AppError {
	return &AppError{
		Code:    code,
		Message: message,
		Err:     cause,
	}
}

// NewValidationError creates a validation AppError with optional field-level details.
func NewValidationError(message string, details map[string]any) *AppError {
	return &AppError{
		Code:    CodeValidation,
		Message: message,
		Details: details,
		Err:     ErrValidation,
	}
}
