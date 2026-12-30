package domain

import (
	"encoding/json"
	"time"

	"github.com/gobanking/backend/internal/money"
	"github.com/google/uuid"
)

// TransactionType identifies the financial operation category.
type TransactionType string

const (
	TransactionTypeDeposit    TransactionType = "DEPOSIT"
	TransactionTypeWithdrawal TransactionType = "WITHDRAWAL"
	TransactionTypeTransfer   TransactionType = "TRANSFER"
)

// IsValid checks whether t is a supported TransactionType.
func (t TransactionType) IsValid() bool {
	switch t {
	case TransactionTypeDeposit, TransactionTypeWithdrawal, TransactionTypeTransfer:
		return true
	default:
		return false
	}
}

// TransactionStatus represents transaction execution state.
type TransactionStatus string

const (
	TransactionStatusCompleted TransactionStatus = "COMPLETED"
	TransactionStatusFailed    TransactionStatus = "FAILED"
	TransactionStatusReversed  TransactionStatus = "REVERSED"
)

// IsValid checks whether s is a supported TransactionStatus.
func (s TransactionStatus) IsValid() bool {
	switch s {
	case TransactionStatusCompleted, TransactionStatusFailed, TransactionStatusReversed:
		return true
	default:
		return false
	}
}

// LedgerEntryType distinguishes account debits from credits.
type LedgerEntryType string

const (
	LedgerEntryDebit  LedgerEntryType = "DEBIT"
	LedgerEntryCredit LedgerEntryType = "CREDIT"
)

// Transaction represents a canonical financial event in the transactions table.
type Transaction struct {
	ID                       uuid.UUID         `json:"id"`
	ReferenceNumber          string            `json:"reference_number"`
	IdempotencyKey           string            `json:"idempotency_key"`
	Type                     TransactionType   `json:"type"`
	Status                   TransactionStatus `json:"status"`
	SourceAccountID          *uuid.UUID        `json:"source_account_id,omitempty"`
	SourceAccountNumber      string            `json:"source_account_number,omitempty"`
	DestinationAccountID     *uuid.UUID        `json:"destination_account_id,omitempty"`
	DestinationAccountNumber string            `json:"destination_account_number,omitempty"`
	AmountMinor              int64             `json:"amount_minor"`
	AmountFormatted          string            `json:"amount_formatted"`
	Currency                 string            `json:"currency"`
	Description              string            `json:"description"`
	InitiatedBy              uuid.UUID         `json:"initiated_by"`
	Metadata                 json.RawMessage   `json:"metadata,omitempty"`
	LedgerEntries            []LedgerEntry     `json:"ledger_entries,omitempty"`
	CreatedAt                time.Time         `json:"created_at"`
}

// PopulateFormatted formats AmountMinor and nested LedgerEntries using deterministic integer formatting.
func (t *Transaction) PopulateFormatted() {
	t.AmountFormatted = money.FormatMinor(t.AmountMinor, t.Currency)
	for i := range t.LedgerEntries {
		t.LedgerEntries[i].PopulateFormatted()
	}
}

// LedgerEntry represents an immutable per-account balance transition row in ledger_entries.
type LedgerEntry struct {
	ID                     uuid.UUID       `json:"id"`
	TransactionID          uuid.UUID       `json:"transaction_id"`
	ReferenceNumber        string          `json:"reference_number,omitempty"`
	TransactionType        TransactionType `json:"transaction_type,omitempty"`
	Description            string          `json:"description,omitempty"`
	AccountID              uuid.UUID       `json:"account_id"`
	AccountNumber          string          `json:"account_number,omitempty"`
	CustomerID             uuid.UUID       `json:"-"`
	EntryType              LedgerEntryType `json:"entry_type"`
	AmountMinor            int64           `json:"amount_minor"`
	AmountFormatted        string          `json:"amount_formatted"`
	Currency               string          `json:"currency"`
	BalanceBeforeMinor     int64           `json:"balance_before_minor"`
	BalanceBeforeFormatted string          `json:"balance_before_formatted"`
	BalanceAfterMinor      int64           `json:"balance_after_minor"`
	BalanceAfterFormatted  string          `json:"balance_after_formatted"`
	CreatedAt              time.Time       `json:"created_at"`
}

// PopulateFormatted computes human-readable fixed-point strings for amount and before/after balances.
func (e *LedgerEntry) PopulateFormatted() {
	e.AmountFormatted = money.FormatMinor(e.AmountMinor, e.Currency)
	e.BalanceBeforeFormatted = money.FormatMinor(e.BalanceBeforeMinor, e.Currency)
	e.BalanceAfterFormatted = money.FormatMinor(e.BalanceAfterMinor, e.Currency)
}

// IdempotencyRecord stores a processed request hash and serialized response payload for safe retry replay.
type IdempotencyRecord struct {
	Key            string
	UserID         uuid.UUID
	Endpoint       string
	RequestHash    string
	TransactionID  *uuid.UUID
	ResponseStatus int
	ResponseBody   json.RawMessage
	CreatedAt      time.Time
	ExpiresAt      time.Time
}

// TransactionFilter specifies query filters for transaction history inspection.
type TransactionFilter struct {
	CustomerID *uuid.UUID
	AccountID  *uuid.UUID
	Type       *TransactionType
	Status     *TransactionStatus
	Search     string
	From       *time.Time
	To         *time.Time
	Pagination PaginationParams
}
