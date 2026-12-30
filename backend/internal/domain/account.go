package domain

import (
	"time"

	"github.com/gobanking/backend/internal/money"
	"github.com/google/uuid"
)

// AccountType classifies supported retail and commercial bank account products.
type AccountType string

const (
	AccountTypeChecking AccountType = "CHECKING"
	AccountTypeSavings  AccountType = "SAVINGS"
	AccountTypeBusiness AccountType = "BUSINESS"
)

// IsValid reports whether t is a supported AccountType.
func (t AccountType) IsValid() bool {
	switch t {
	case AccountTypeChecking, AccountTypeSavings, AccountTypeBusiness:
		return true
	default:
		return false
	}
}

// AccountStatus represents the lifecycle state of a bank account.
type AccountStatus string

const (
	AccountStatusActive AccountStatus = "ACTIVE"
	AccountStatusFrozen AccountStatus = "FROZEN"
	AccountStatusClosed AccountStatus = "CLOSED"
)

// IsValid reports whether s is a supported AccountStatus.
func (s AccountStatus) IsValid() bool {
	switch s {
	case AccountStatusActive, AccountStatusFrozen, AccountStatusClosed:
		return true
	default:
		return false
	}
}

// Account represents a bank account storing exact int64 minor-unit balances.
type Account struct {
	ID               uuid.UUID     `json:"id"`
	CustomerID       uuid.UUID     `json:"customer_id"`
	CustomerName     string        `json:"customer_name,omitempty"`
	CustomerNumber   string        `json:"customer_number,omitempty"`
	AccountNumber    string        `json:"account_number"`
	AccountType      AccountType   `json:"account_type"`
	Currency         string        `json:"currency"`
	BalanceMinor     int64         `json:"balance_minor"`
	BalanceFormatted string        `json:"balance_formatted"`
	Status           AccountStatus `json:"status"`
	Version          int64         `json:"version"`
	OpenedBy         *uuid.UUID    `json:"opened_by,omitempty"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
	ClosedAt         *time.Time    `json:"closed_at,omitempty"`
}

// PopulateFormatted computes deterministic string representations from minor-unit integers.
func (a *Account) PopulateFormatted() {
	a.BalanceFormatted = money.FormatMinor(a.BalanceMinor, a.Currency)
}

// AccountBalanceSummary provides current balance and double-entry ledger reconciliation metrics.
type AccountBalanceSummary struct {
	AccountID             uuid.UUID     `json:"account_id"`
	AccountNumber         string        `json:"account_number"`
	AccountType           AccountType   `json:"account_type"`
	Status                AccountStatus `json:"status"`
	Currency              string        `json:"currency"`
	BalanceMinor          int64         `json:"balance_minor"`
	BalanceFormatted      string        `json:"balance_formatted"`
	TotalCreditsMinor     int64         `json:"total_credits_minor"`
	TotalCreditsFormatted string        `json:"total_credits_formatted"`
	TotalDebitsMinor      int64         `json:"total_debits_minor"`
	TotalDebitsFormatted  string        `json:"total_debits_formatted"`
	NetLedgerBalanceMinor int64         `json:"net_ledger_balance_minor"`
	LedgerEntryCount      int64         `json:"ledger_entry_count"`
	IsReconciled          bool          `json:"is_reconciled"`
	AsOf                  time.Time     `json:"as_of"`
}

// PopulateFormatted formats all minor-unit fields on AccountBalanceSummary.
func (s *AccountBalanceSummary) PopulateFormatted() {
	s.BalanceFormatted = money.FormatMinor(s.BalanceMinor, s.Currency)
	s.TotalCreditsFormatted = money.FormatMinor(s.TotalCreditsMinor, s.Currency)
	s.TotalDebitsFormatted = money.FormatMinor(s.TotalDebitsMinor, s.Currency)
	s.NetLedgerBalanceMinor = s.TotalCreditsMinor - s.TotalDebitsMinor
	s.IsReconciled = s.BalanceMinor == s.NetLedgerBalanceMinor
}

// AccountFilter specifies search and filtering predicates for listing bank accounts.
type AccountFilter struct {
	CustomerID  *uuid.UUID
	AccountType *AccountType
	Status      *AccountStatus
	Currency    string
	Search      string
	Pagination  PaginationParams
}
