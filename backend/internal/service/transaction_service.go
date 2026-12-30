package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/money"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

const (
	endpointDeposit    = "POST:/api/v1/transactions/deposit"
	endpointWithdrawal = "POST:/api/v1/transactions/withdrawal"
	endpointTransfer   = "POST:/api/v1/transactions/transfer"
)

// DepositInput specifies parameters for crediting an active bank account.
type DepositInput struct {
	IdempotencyKey string
	AccountID      *uuid.UUID
	AccountNumber  string
	AmountMinor    *int64
	AmountDecimal  string
	Currency       string
	Description    string
}

// WithdrawalInput specifies parameters for debiting an active bank account.
type WithdrawalInput struct {
	IdempotencyKey string
	AccountID      *uuid.UUID
	AccountNumber  string
	AmountMinor    *int64
	AmountDecimal  string
	Currency       string
	Description    string
}

// TransferInput specifies parameters for an atomic PostgreSQL fund transfer between two distinct accounts.
type TransferInput struct {
	IdempotencyKey           string
	SourceAccountID          *uuid.UUID
	SourceAccountNumber      string
	DestinationAccountID     *uuid.UUID
	DestinationAccountNumber string
	AmountMinor              *int64
	AmountDecimal            string
	Currency                 string
	Description              string
}

// TransactionExecutionResult wraps a Transaction along with an idempotency replay indicator.
type TransactionExecutionResult struct {
	Transaction *domain.Transaction
	Replayed    bool
}

// TransactionService orchestrates ACID deposits, withdrawals, deadlock-free transfers, idempotency, and ledger queries.
type TransactionService struct {
	txMgr       database.TxManager
	accountRepo repository.AccountRepository
	txRepo      repository.TransactionRepository
	idemRepo    repository.IdempotencyRepository
	auditSvc    *AuditService
}

// NewTransactionService constructs a TransactionService.
func NewTransactionService(
	txMgr database.TxManager,
	accountRepo repository.AccountRepository,
	txRepo repository.TransactionRepository,
	idemRepo repository.IdempotencyRepository,
	auditSvc *AuditService,
) *TransactionService {
	return &TransactionService{
		txMgr:       txMgr,
		accountRepo: accountRepo,
		txRepo:      txRepo,
		idemRepo:    idemRepo,
		auditSvc:    auditSvc,
	}
}

// Deposit executes an idempotent, atomic credit against an active destination account.
func (s *TransactionService) Deposit(ctx context.Context, actor domain.Actor, input DepositInput) (*TransactionExecutionResult, error) {
	idemKey, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	desc, err := sanitizeDescription(input.Description, "Account deposit")
	if err != nil {
		return nil, err
	}

	acctRefKey, err := buildAccountLookupKey(input.AccountID, input.AccountNumber, "account_id or account_number")
	if err != nil {
		return nil, err
	}
	reqHash := computeRequestHash(endpointDeposit, "", acctRefKey, input.AmountMinor, input.AmountDecimal, input.Currency, desc)

	var result TransactionExecutionResult
	err = s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		replayedTx, replayed, err := s.checkIdempotency(txCtx, actor.UserID, idemKey, endpointDeposit, reqHash)
		if err != nil {
			return err
		}
		if replayed {
			result = TransactionExecutionResult{Transaction: replayedTx, Replayed: true}
			return nil
		}

		destID, err := s.resolveAccountID(txCtx, input.AccountID, input.AccountNumber)
		if err != nil {
			return err
		}

		lockedAcct, err := s.accountRepo.GetByIDForUpdate(txCtx, destID)
		if err != nil {
			return err
		}
		if err := enforceAccountOwnerOrStaff(actor, lockedAcct, "deposit into"); err != nil {
			return err
		}
		if err := ensureAccountActive(lockedAcct, "destination"); err != nil {
			return err
		}

		amountMinor, err := resolveTransactionMinor(input.AmountMinor, input.AmountDecimal, input.Currency, lockedAcct.Currency)
		if err != nil {
			return err
		}

		newBalance, err := money.CheckedAdd(lockedAcct.BalanceMinor, amountMinor)
		if err != nil {
			return domain.NewValidationError(err.Error(), nil)
		}

		if _, err := s.accountRepo.UpdateBalance(txCtx, lockedAcct.ID, newBalance); err != nil {
			return err
		}

		txRec := &domain.Transaction{
			IdempotencyKey:           idemKey,
			Type:                     domain.TransactionTypeDeposit,
			Status:                   domain.TransactionStatusCompleted,
			DestinationAccountID:     &lockedAcct.ID,
			DestinationAccountNumber: lockedAcct.AccountNumber,
			AmountMinor:              amountMinor,
			Currency:                 lockedAcct.Currency,
			Description:              desc,
			InitiatedBy:              actor.UserID,
		}
		if err := s.txRepo.Create(txCtx, txRec); err != nil {
			return err
		}

		le := domain.LedgerEntry{
			TransactionID:      txRec.ID,
			AccountID:          lockedAcct.ID,
			AccountNumber:      lockedAcct.AccountNumber,
			CustomerID:         lockedAcct.CustomerID,
			EntryType:          domain.LedgerEntryCredit,
			AmountMinor:        amountMinor,
			Currency:           lockedAcct.Currency,
			BalanceBeforeMinor: lockedAcct.BalanceMinor,
			BalanceAfterMinor:  newBalance,
		}
		if err := s.txRepo.CreateLedgerEntry(txCtx, &le); err != nil {
			return err
		}
		txRec.LedgerEntries = []domain.LedgerEntry{le}
		txRec.PopulateFormatted()

		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditTransactionDeposit,
			EntityType: domain.EntityTransaction,
			EntityID:   &txRec.ID,
			OldValues:  map[string]any{"account_id": lockedAcct.ID, "balance_minor": lockedAcct.BalanceMinor},
			NewValues: map[string]any{
				"reference_number": txRec.ReferenceNumber,
				"account_id":       lockedAcct.ID,
				"account_number":   lockedAcct.AccountNumber,
				"amount_minor":     amountMinor,
				"currency":         lockedAcct.Currency,
				"balance_minor":    newBalance,
			},
		}); err != nil {
			return err
		}

		scopedTx := filterLedgerPrivacy(actor, txRec)
		if err := s.saveIdempotencyResponse(txCtx, actor.UserID, idemKey, endpointDeposit, reqHash, scopedTx); err != nil {
			return err
		}

		result = TransactionExecutionResult{Transaction: scopedTx, Replayed: false}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// Withdraw executes an idempotent, pessimistic-locked debit with strict negative-balance prevention.
func (s *TransactionService) Withdraw(ctx context.Context, actor domain.Actor, input WithdrawalInput) (*TransactionExecutionResult, error) {
	idemKey, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	desc, err := sanitizeDescription(input.Description, "Account withdrawal")
	if err != nil {
		return nil, err
	}

	acctRefKey, err := buildAccountLookupKey(input.AccountID, input.AccountNumber, "account_id or account_number")
	if err != nil {
		return nil, err
	}
	reqHash := computeRequestHash(endpointWithdrawal, acctRefKey, "", input.AmountMinor, input.AmountDecimal, input.Currency, desc)

	var result TransactionExecutionResult
	err = s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		replayedTx, replayed, err := s.checkIdempotency(txCtx, actor.UserID, idemKey, endpointWithdrawal, reqHash)
		if err != nil {
			return err
		}
		if replayed {
			result = TransactionExecutionResult{Transaction: replayedTx, Replayed: true}
			return nil
		}

		sourceID, err := s.resolveAccountID(txCtx, input.AccountID, input.AccountNumber)
		if err != nil {
			return err
		}

		lockedAcct, err := s.accountRepo.GetByIDForUpdate(txCtx, sourceID)
		if err != nil {
			return err
		}
		if err := enforceAccountOwnerOrStaff(actor, lockedAcct, "withdraw from"); err != nil {
			return err
		}
		if err := ensureAccountActive(lockedAcct, "source"); err != nil {
			return err
		}

		amountMinor, err := resolveTransactionMinor(input.AmountMinor, input.AmountDecimal, input.Currency, lockedAcct.Currency)
		if err != nil {
			return err
		}

		if lockedAcct.BalanceMinor < amountMinor {
			return domain.NewError(
				domain.CodeInsufficientFunds,
				fmt.Sprintf(
					"insufficient funds: available %s %s, requested %s %s",
					money.FormatMinor(lockedAcct.BalanceMinor, lockedAcct.Currency),
					lockedAcct.Currency,
					money.FormatMinor(amountMinor, lockedAcct.Currency),
					lockedAcct.Currency,
				),
				domain.ErrInsufficientFunds,
			)
		}

		newBalance, err := money.CheckedSub(lockedAcct.BalanceMinor, amountMinor)
		if err != nil || newBalance < 0 {
			return domain.NewError(domain.CodeInsufficientFunds, "insufficient account balance", domain.ErrInsufficientFunds)
		}

		if _, err := s.accountRepo.UpdateBalance(txCtx, lockedAcct.ID, newBalance); err != nil {
			return err
		}

		txRec := &domain.Transaction{
			IdempotencyKey:      idemKey,
			Type:                domain.TransactionTypeWithdrawal,
			Status:              domain.TransactionStatusCompleted,
			SourceAccountID:     &lockedAcct.ID,
			SourceAccountNumber: lockedAcct.AccountNumber,
			AmountMinor:         amountMinor,
			Currency:            lockedAcct.Currency,
			Description:         desc,
			InitiatedBy:         actor.UserID,
		}
		if err := s.txRepo.Create(txCtx, txRec); err != nil {
			return err
		}

		le := domain.LedgerEntry{
			TransactionID:      txRec.ID,
			AccountID:          lockedAcct.ID,
			AccountNumber:      lockedAcct.AccountNumber,
			CustomerID:         lockedAcct.CustomerID,
			EntryType:          domain.LedgerEntryDebit,
			AmountMinor:        amountMinor,
			Currency:           lockedAcct.Currency,
			BalanceBeforeMinor: lockedAcct.BalanceMinor,
			BalanceAfterMinor:  newBalance,
		}
		if err := s.txRepo.CreateLedgerEntry(txCtx, &le); err != nil {
			return err
		}
		txRec.LedgerEntries = []domain.LedgerEntry{le}
		txRec.PopulateFormatted()

		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditTransactionWithdrawal,
			EntityType: domain.EntityTransaction,
			EntityID:   &txRec.ID,
			OldValues:  map[string]any{"account_id": lockedAcct.ID, "balance_minor": lockedAcct.BalanceMinor},
			NewValues: map[string]any{
				"reference_number": txRec.ReferenceNumber,
				"account_id":       lockedAcct.ID,
				"account_number":   lockedAcct.AccountNumber,
				"amount_minor":     amountMinor,
				"currency":         lockedAcct.Currency,
				"balance_minor":    newBalance,
			},
		}); err != nil {
			return err
		}

		scopedTx := filterLedgerPrivacy(actor, txRec)
		if err := s.saveIdempotencyResponse(txCtx, actor.UserID, idemKey, endpointWithdrawal, reqHash, scopedTx); err != nil {
			return err
		}

		result = TransactionExecutionResult{Transaction: scopedTx, Replayed: false}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// Transfer executes a deadlock-free ACID PostgreSQL money transfer between two distinct active accounts.
func (s *TransactionService) Transfer(ctx context.Context, actor domain.Actor, input TransferInput) (*TransactionExecutionResult, error) {
	idemKey, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	desc, err := sanitizeDescription(input.Description, "Fund transfer")
	if err != nil {
		return nil, err
	}

	srcKey, err := buildAccountLookupKey(input.SourceAccountID, input.SourceAccountNumber, "source_account_id or source_account_number")
	if err != nil {
		return nil, err
	}
	dstKey, err := buildAccountLookupKey(input.DestinationAccountID, input.DestinationAccountNumber, "destination_account_id or destination_account_number")
	if err != nil {
		return nil, err
	}
	reqHash := computeRequestHash(endpointTransfer, srcKey, dstKey, input.AmountMinor, input.AmountDecimal, input.Currency, desc)

	var result TransactionExecutionResult
	err = s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		replayedTx, replayed, err := s.checkIdempotency(txCtx, actor.UserID, idemKey, endpointTransfer, reqHash)
		if err != nil {
			return err
		}
		if replayed {
			result = TransactionExecutionResult{Transaction: replayedTx, Replayed: true}
			return nil
		}

		sourceID, err := s.resolveAccountID(txCtx, input.SourceAccountID, input.SourceAccountNumber)
		if err != nil {
			return err
		}
		destID, err := s.resolveAccountID(txCtx, input.DestinationAccountID, input.DestinationAccountNumber)
		if err != nil {
			return err
		}
		if sourceID == destID {
			return domain.NewError(domain.CodeSameAccountTransfer, "source and destination accounts must be different", domain.ErrSameAccountTransfer)
		}

		// Canonical ascending UUID lock acquisition eliminates AB-BA deadlocks across concurrent bidirectional transfers.
		lockedPair, err := s.accountRepo.LockPairForUpdate(txCtx, sourceID, destID)
		if err != nil {
			return err
		}
		srcAcct := lockedPair[sourceID]
		dstAcct := lockedPair[destID]

		if err := enforceAccountOwnerOrStaff(actor, srcAcct, "transfer funds from"); err != nil {
			return err
		}
		if err := ensureAccountActive(srcAcct, "source"); err != nil {
			return err
		}
		if err := ensureAccountActive(dstAcct, "destination"); err != nil {
			return err
		}

		if srcAcct.Currency != dstAcct.Currency {
			return domain.NewError(
				domain.CodeCurrencyMismatch,
				fmt.Sprintf("currency mismatch between source (%s) and destination (%s) accounts", srcAcct.Currency, dstAcct.Currency),
				domain.ErrCurrencyMismatch,
			)
		}

		amountMinor, err := resolveTransactionMinor(input.AmountMinor, input.AmountDecimal, input.Currency, srcAcct.Currency)
		if err != nil {
			return err
		}

		if srcAcct.BalanceMinor < amountMinor {
			return domain.NewError(
				domain.CodeInsufficientFunds,
				fmt.Sprintf(
					"insufficient funds in source account %s: available %s %s, requested %s %s",
					srcAcct.AccountNumber,
					money.FormatMinor(srcAcct.BalanceMinor, srcAcct.Currency),
					srcAcct.Currency,
					money.FormatMinor(amountMinor, srcAcct.Currency),
					srcAcct.Currency,
				),
				domain.ErrInsufficientFunds,
			)
		}

		newSrcBalance, err := money.CheckedSub(srcAcct.BalanceMinor, amountMinor)
		if err != nil || newSrcBalance < 0 {
			return domain.NewError(domain.CodeInsufficientFunds, "insufficient source account balance", domain.ErrInsufficientFunds)
		}
		newDstBalance, err := money.CheckedAdd(dstAcct.BalanceMinor, amountMinor)
		if err != nil {
			return domain.NewValidationError(err.Error(), nil)
		}

		if _, err := s.accountRepo.UpdateBalance(txCtx, srcAcct.ID, newSrcBalance); err != nil {
			return err
		}
		if _, err := s.accountRepo.UpdateBalance(txCtx, dstAcct.ID, newDstBalance); err != nil {
			return err
		}

		txRec := &domain.Transaction{
			IdempotencyKey:           idemKey,
			Type:                     domain.TransactionTypeTransfer,
			Status:                   domain.TransactionStatusCompleted,
			SourceAccountID:          &srcAcct.ID,
			SourceAccountNumber:      srcAcct.AccountNumber,
			DestinationAccountID:     &dstAcct.ID,
			DestinationAccountNumber: dstAcct.AccountNumber,
			AmountMinor:              amountMinor,
			Currency:                 srcAcct.Currency,
			Description:              desc,
			InitiatedBy:              actor.UserID,
		}
		if err := s.txRepo.Create(txCtx, txRec); err != nil {
			return err
		}

		debitEntry := domain.LedgerEntry{
			TransactionID:      txRec.ID,
			AccountID:          srcAcct.ID,
			AccountNumber:      srcAcct.AccountNumber,
			CustomerID:         srcAcct.CustomerID,
			EntryType:          domain.LedgerEntryDebit,
			AmountMinor:        amountMinor,
			Currency:           srcAcct.Currency,
			BalanceBeforeMinor: srcAcct.BalanceMinor,
			BalanceAfterMinor:  newSrcBalance,
		}
		if err := s.txRepo.CreateLedgerEntry(txCtx, &debitEntry); err != nil {
			return err
		}

		creditEntry := domain.LedgerEntry{
			TransactionID:      txRec.ID,
			AccountID:          dstAcct.ID,
			AccountNumber:      dstAcct.AccountNumber,
			CustomerID:         dstAcct.CustomerID,
			EntryType:          domain.LedgerEntryCredit,
			AmountMinor:        amountMinor,
			Currency:           dstAcct.Currency,
			BalanceBeforeMinor: dstAcct.BalanceMinor,
			BalanceAfterMinor:  newDstBalance,
		}
		if err := s.txRepo.CreateLedgerEntry(txCtx, &creditEntry); err != nil {
			return err
		}

		txRec.LedgerEntries = []domain.LedgerEntry{debitEntry, creditEntry}
		txRec.PopulateFormatted()

		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditTransactionTransfer,
			EntityType: domain.EntityTransaction,
			EntityID:   &txRec.ID,
			OldValues: map[string]any{
				"source_account_id":      srcAcct.ID,
				"source_balance_minor":   srcAcct.BalanceMinor,
				"destination_account_id": dstAcct.ID,
				"dest_balance_minor":     dstAcct.BalanceMinor,
			},
			NewValues: map[string]any{
				"reference_number":       txRec.ReferenceNumber,
				"source_account_id":      srcAcct.ID,
				"source_account_number":  srcAcct.AccountNumber,
				"source_balance_minor":   newSrcBalance,
				"destination_account_id": dstAcct.ID,
				"dest_account_number":    dstAcct.AccountNumber,
				"dest_balance_minor":     newDstBalance,
				"amount_minor":           amountMinor,
				"currency":               srcAcct.Currency,
			},
		}); err != nil {
			return err
		}

		scopedTx := filterLedgerPrivacy(actor, txRec)
		if err := s.saveIdempotencyResponse(txCtx, actor.UserID, idemKey, endpointTransfer, reqHash, scopedTx); err != nil {
			return err
		}

		result = TransactionExecutionResult{Transaction: scopedTx, Replayed: false}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// GetByID retrieves a single transaction, enforcing ownership visibility and peer-balance privacy for CUSTOMER roles.
func (s *TransactionService) GetByID(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.Transaction, error) {
	txRec, err := s.txRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !isStaffRole(actor.Role) {
		if actor.CustomerID == nil {
			return nil, domain.NewError(domain.CodeForbidden, "access denied", domain.ErrForbidden)
		}
		ownsParticipant := false
		for _, le := range txRec.LedgerEntries {
			if le.CustomerID == *actor.CustomerID {
				ownsParticipant = true
				break
			}
		}
		if !ownsParticipant {
			return nil, domain.NewError(domain.CodeForbidden, "you do not have permission to view this transaction", domain.ErrForbidden)
		}
	}
	return filterLedgerPrivacy(actor, txRec), nil
}

// List retrieves paginated transaction history, scoping automatically to actor's accounts for CUSTOMER principals.
func (s *TransactionService) List(ctx context.Context, actor domain.Actor, filter domain.TransactionFilter) (domain.PaginatedResult[domain.Transaction], error) {
	if !isStaffRole(actor.Role) {
		if actor.CustomerID == nil {
			return domain.NewPaginatedResult([]domain.Transaction{}, 0, 1, 20), nil
		}
		// If customer filters by a specific AccountID, verify they actually own that account first.
		if filter.AccountID != nil {
			acct, err := s.accountRepo.GetByID(ctx, *filter.AccountID)
			if err != nil {
				return domain.PaginatedResult[domain.Transaction]{}, err
			}
			if acct.CustomerID != *actor.CustomerID {
				return domain.PaginatedResult[domain.Transaction]{}, domain.NewError(domain.CodeForbidden, "you do not own the requested account", domain.ErrForbidden)
			}
		}
		filter.CustomerID = actor.CustomerID
	}
	return s.txRepo.List(ctx, filter)
}

// ListAccountLedger returns immutable double-entry ledger history for a bank account after checking read access.
func (s *TransactionService) ListAccountLedger(
	ctx context.Context,
	actor domain.Actor,
	accountID uuid.UUID,
	from, to *time.Time,
	pagination domain.PaginationParams,
) (domain.PaginatedResult[domain.LedgerEntry], error) {
	acct, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return domain.PaginatedResult[domain.LedgerEntry]{}, err
	}
	if err := enforceAccountReadAccess(actor, acct); err != nil {
		return domain.PaginatedResult[domain.LedgerEntry]{}, err
	}
	return s.txRepo.ListLedgerByAccount(ctx, accountID, from, to, pagination)
}

func (s *TransactionService) checkIdempotency(
	ctx context.Context,
	userID uuid.UUID,
	key string,
	endpoint string,
	requestHash string,
) (*domain.Transaction, bool, error) {
	if err := s.idemRepo.AcquireKeyLock(ctx, key); err != nil {
		return nil, false, err
	}
	existing, err := s.idemRepo.Get(ctx, key)
	if err != nil {
		return nil, false, err
	}
	if existing == nil {
		return nil, false, nil
	}

	if existing.UserID != userID || existing.Endpoint != endpoint || existing.RequestHash != requestHash {
		return nil, false, domain.NewError(
			domain.CodeIdempotencyPayloadDiffer,
			"idempotency key was already used with different request parameters",
			domain.ErrIdempotencyPayloadDiffer,
		)
	}

	var cachedTx domain.Transaction
	if err := json.Unmarshal(existing.ResponseBody, &cachedTx); err != nil {
		return nil, false, fmt.Errorf("decode cached idempotent transaction: %w", err)
	}
	return &cachedTx, true, nil
}

func (s *TransactionService) saveIdempotencyResponse(
	ctx context.Context,
	userID uuid.UUID,
	key string,
	endpoint string,
	requestHash string,
	txRec *domain.Transaction,
) error {
	payload, err := json.Marshal(txRec)
	if err != nil {
		return fmt.Errorf("marshal idempotent transaction response: %w", err)
	}
	txID := txRec.ID
	return s.idemRepo.Save(ctx, &domain.IdempotencyRecord{
		Key:            key,
		UserID:         userID,
		Endpoint:       endpoint,
		RequestHash:    requestHash,
		TransactionID:  &txID,
		ResponseStatus: http.StatusCreated,
		ResponseBody:   payload,
	})
}

func (s *TransactionService) resolveAccountID(ctx context.Context, id *uuid.UUID, acctNumber string) (uuid.UUID, error) {
	if id != nil && *id != uuid.Nil {
		return *id, nil
	}
	norm := strings.ToUpper(strings.TrimSpace(acctNumber))
	if norm == "" {
		return uuid.Nil, domain.NewValidationError("account_id or account_number is required", nil)
	}
	acct, err := s.accountRepo.GetByAccountNumber(ctx, norm)
	if err != nil {
		return uuid.Nil, err
	}
	return acct.ID, nil
}

func validateIdempotencyKey(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", domain.NewError(
			domain.CodeIdempotencyKeyRequired,
			"Idempotency-Key header is required for financial transactions",
			domain.ErrIdempotencyKeyRequired,
		)
	}
	if len(trimmed) > 128 {
		return "", domain.NewValidationError("Idempotency-Key must not exceed 128 characters", map[string]any{
			"idempotency_key": "max length is 128 characters",
		})
	}
	return trimmed, nil
}

func sanitizeDescription(raw, fallback string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	if len([]rune(trimmed)) > 255 {
		return "", domain.NewValidationError("description must not exceed 255 characters", map[string]any{
			"description": "max length is 255 characters",
		})
	}
	return trimmed, nil
}

func buildAccountLookupKey(id *uuid.UUID, acctNumber string, fieldLabel string) (string, error) {
	if id != nil && *id != uuid.Nil {
		return "id:" + id.String(), nil
	}
	norm := strings.ToUpper(strings.TrimSpace(acctNumber))
	if norm != "" {
		return "num:" + norm, nil
	}
	return "", domain.NewValidationError(fieldLabel+" is required", nil)
}

func computeRequestHash(
	endpoint, srcKey, dstKey string,
	amountMinor *int64,
	amountDecimal, currency, desc string,
) string {
	minorToken := "nil"
	if amountMinor != nil {
		minorToken = fmt.Sprintf("%d", *amountMinor)
	}
	canonical := strings.Join([]string{
		endpoint,
		srcKey,
		dstKey,
		minorToken,
		strings.TrimSpace(amountDecimal),
		strings.ToUpper(strings.TrimSpace(currency)),
		desc,
	}, "|")
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

func resolveTransactionMinor(
	amountMinor *int64,
	amountDecimal string,
	requestedCurrency string,
	accountCurrency string,
) (int64, error) {
	reqCur := money.NormalizeCurrency(requestedCurrency)
	if reqCur != "" && reqCur != accountCurrency {
		return 0, domain.NewError(
			domain.CodeCurrencyMismatch,
			fmt.Sprintf("requested currency %s does not match account currency %s", reqCur, accountCurrency),
			domain.ErrCurrencyMismatch,
		)
	}

	var resolved int64
	hasMinor := amountMinor != nil
	hasDec := strings.TrimSpace(amountDecimal) != ""

	if !hasMinor && !hasDec {
		return 0, domain.NewValidationError("either amount_minor (integer minor units) or amount (exact decimal string) is required", map[string]any{
			"amount_minor": "required if amount is omitted",
		})
	}

	if hasDec {
		parsed, err := money.ParseDecimal(amountDecimal, accountCurrency)
		if err != nil {
			return 0, domain.NewValidationError("invalid decimal amount: "+err.Error(), map[string]any{
				"amount": err.Error(),
			})
		}
		if hasMinor && *amountMinor != parsed.Minor {
			return 0, domain.NewValidationError("amount_minor and amount decimal string do not match", nil)
		}
		resolved = parsed.Minor
	} else {
		resolved = *amountMinor
	}

	if err := money.ValidateTransactionMinor(resolved, accountCurrency); err != nil {
		return 0, domain.NewValidationError(err.Error(), map[string]any{"amount_minor": err.Error()})
	}
	return resolved, nil
}

func enforceAccountOwnerOrStaff(actor domain.Actor, acct *domain.Account, verb string) error {
	if isStaffRole(actor.Role) {
		return nil
	}
	if actor.CustomerID == nil || *actor.CustomerID != acct.CustomerID {
		return domain.NewError(
			domain.CodeForbidden,
			fmt.Sprintf("customers can only %s their own bank accounts", verb),
			domain.ErrForbidden,
		)
	}
	return nil
}

func ensureAccountActive(acct *domain.Account, label string) error {
	switch acct.Status {
	case domain.AccountStatusActive:
		return nil
	case domain.AccountStatusFrozen:
		return domain.NewError(
			domain.CodeAccountFrozen,
			fmt.Sprintf("%s account %s is currently FROZEN", label, acct.AccountNumber),
			domain.ErrAccountFrozen,
		)
	case domain.AccountStatusClosed:
		return domain.NewError(
			domain.CodeAccountClosed,
			fmt.Sprintf("%s account %s is CLOSED", label, acct.AccountNumber),
			domain.ErrAccountClosed,
		)
	default:
		return domain.NewError(
			domain.CodeAccountInactive,
			fmt.Sprintf("%s account %s is not active", label, acct.AccountNumber),
			domain.ErrValidation,
		)
	}
}

// filterLedgerPrivacy ensures a CUSTOMER principal only sees ledger balance proofs for accounts they own,
// preventing peer account balances from leaking across customer-to-customer fund transfers.
func filterLedgerPrivacy(actor domain.Actor, txRec *domain.Transaction) *domain.Transaction {
	if isStaffRole(actor.Role) || actor.CustomerID == nil {
		return txRec
	}
	clone := *txRec
	filtered := make([]domain.LedgerEntry, 0, len(txRec.LedgerEntries))
	for _, le := range txRec.LedgerEntries {
		if le.CustomerID == *actor.CustomerID {
			filtered = append(filtered, le)
		}
	}
	clone.LedgerEntries = filtered
	return &clone
}
