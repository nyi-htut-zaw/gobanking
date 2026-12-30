package service

import (
	"context"
	"strings"
	"time"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/money"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

// OpenAccountInput specifies attributes for opening a new bank account.
type OpenAccountInput struct {
	CustomerID  *uuid.UUID
	AccountType domain.AccountType
	Currency    string
}

// AccountService orchestrates bank account lifecycle, RBAC ownership checks, and balance reconciliation.
type AccountService struct {
	txMgr        database.TxManager
	accountRepo  repository.AccountRepository
	customerRepo repository.CustomerRepository
	auditSvc     *AuditService
}

// NewAccountService constructs an AccountService.
func NewAccountService(
	txMgr database.TxManager,
	accountRepo repository.AccountRepository,
	customerRepo repository.CustomerRepository,
	auditSvc *AuditService,
) *AccountService {
	return &AccountService{
		txMgr:        txMgr,
		accountRepo:  accountRepo,
		customerRepo: customerRepo,
		auditSvc:     auditSvc,
	}
}

// OpenAccount validates KYC and customer eligibility, creates a zero-balance account, and logs an audit entry.
func (s *AccountService) OpenAccount(ctx context.Context, actor domain.Actor, input OpenAccountInput) (*domain.Account, error) {
	if !input.AccountType.IsValid() {
		return nil, domain.NewValidationError("invalid account_type", map[string]any{
			"account_type": "must be CHECKING, SAVINGS, or BUSINESS",
		})
	}

	currency := money.NormalizeCurrency(input.Currency)
	if currency == "" {
		currency = "USD"
	}
	if _, err := money.CurrencyExponent(currency); err != nil {
		return nil, domain.NewValidationError("unsupported currency code", map[string]any{"currency": err.Error()})
	}

	var targetCustomerID uuid.UUID
	if isStaffRole(actor.Role) {
		if input.CustomerID == nil || *input.CustomerID == uuid.Nil {
			return nil, domain.NewValidationError("customer_id is required when staff opens an account", map[string]any{"customer_id": "required"})
		}
		targetCustomerID = *input.CustomerID
	} else {
		if actor.CustomerID == nil {
			return nil, domain.NewError(domain.CodeForbidden, "authenticated user has no linked customer profile", domain.ErrForbidden)
		}
		if input.CustomerID != nil && *input.CustomerID != *actor.CustomerID {
			return nil, domain.NewError(domain.CodeForbidden, "customers can only open accounts for themselves", domain.ErrForbidden)
		}
		targetCustomerID = *actor.CustomerID
	}

	var opened *domain.Account
	err := s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		cust, err := s.customerRepo.GetByID(txCtx, targetCustomerID)
		if err != nil {
			return err
		}
		if cust.Status != domain.CustomerStatusActive {
			return domain.NewError(domain.CodeCustomerInactive, "customer profile must be ACTIVE to open an account", domain.ErrValidation)
		}
		if cust.KYCStatus != domain.KYCVerified {
			return domain.NewError(domain.CodeKYCRequired, "customer KYC status must be VERIFIED before opening a bank account", domain.ErrKYCRequired)
		}

		openerID := actor.UserID
		acct := &domain.Account{
			CustomerID:   cust.ID,
			AccountType:  input.AccountType,
			Currency:     currency,
			BalanceMinor: 0,
			Status:       domain.AccountStatusActive,
			OpenedBy:     &openerID,
		}
		if err := s.accountRepo.Create(txCtx, acct); err != nil {
			return err
		}

		// Reload joined metadata (customer_name, customer_number).
		fullAcct, err := s.accountRepo.GetByID(txCtx, acct.ID)
		if err != nil {
			return err
		}

		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditAccountOpened,
			EntityType: domain.EntityAccount,
			EntityID:   &fullAcct.ID,
			NewValues: map[string]any{
				"account_number": fullAcct.AccountNumber,
				"customer_id":    fullAcct.CustomerID,
				"account_type":   fullAcct.AccountType,
				"currency":       fullAcct.Currency,
				"status":         fullAcct.Status,
			},
		}); err != nil {
			return err
		}
		opened = fullAcct
		return nil
	})
	if err != nil {
		return nil, err
	}
	return opened, nil
}

// GetByID retrieves a single bank account with strict customer ownership enforcement.
func (s *AccountService) GetByID(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.Account, error) {
	acct, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := enforceAccountReadAccess(actor, acct); err != nil {
		return nil, err
	}
	return acct, nil
}

// GetBalanceSummary returns current balance and double-entry ledger reconciliation proof for an account.
func (s *AccountService) GetBalanceSummary(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.AccountBalanceSummary, error) {
	acct, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := enforceAccountReadAccess(actor, acct); err != nil {
		return nil, err
	}
	return s.accountRepo.GetBalanceSummary(ctx, id)
}

// List returns paginated accounts, scoping results strictly to actor.CustomerID when called by a CUSTOMER.
func (s *AccountService) List(ctx context.Context, actor domain.Actor, filter domain.AccountFilter) (domain.PaginatedResult[domain.Account], error) {
	if !isStaffRole(actor.Role) {
		if actor.CustomerID == nil {
			return domain.NewPaginatedResult([]domain.Account{}, 0, 1, 20), nil
		}
		filter.CustomerID = actor.CustomerID
	}
	return s.accountRepo.List(ctx, filter)
}

// UpdateStatus freezes, unfreezes, or closes an account under an exclusive FOR UPDATE lock (ADMIN/TELLER only).
func (s *AccountService) UpdateStatus(ctx context.Context, actor domain.Actor, id uuid.UUID, newStatus domain.AccountStatus, reason string) (*domain.Account, error) {
	if !isStaffRole(actor.Role) {
		return nil, domain.NewError(domain.CodeForbidden, "only ADMIN or TELLER can modify account status", domain.ErrForbidden)
	}
	if !newStatus.IsValid() {
		return nil, domain.NewValidationError("invalid account status", map[string]any{"status": "must be ACTIVE, FROZEN, or CLOSED"})
	}

	var updated *domain.Account
	err := s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		locked, err := s.accountRepo.GetByIDForUpdate(txCtx, id)
		if err != nil {
			return err
		}

		if locked.Status == domain.AccountStatusClosed {
			return domain.NewError(domain.CodeAccountClosed, "closed accounts cannot be reopened or modified", domain.ErrAccountClosed)
		}

		var closedAt *time.Time
		if newStatus == domain.AccountStatusClosed {
			if locked.BalanceMinor != 0 {
				return domain.NewError(
					domain.CodeAccountNonZeroBalance,
					"account balance must be 0.00 before closing",
					domain.ErrAccountNonZeroBalance,
				)
			}
			now := time.Now().UTC()
			closedAt = &now
		}

		after, err := s.accountRepo.UpdateStatus(txCtx, id, newStatus, closedAt)
		if err != nil {
			return err
		}

		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditAccountStatusChanged,
			EntityType: domain.EntityAccount,
			EntityID:   &id,
			OldValues:  map[string]any{"status": locked.Status},
			NewValues:  map[string]any{"status": after.Status, "reason": strings.TrimSpace(reason)},
		}); err != nil {
			return err
		}

		updated = after
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func enforceAccountReadAccess(actor domain.Actor, acct *domain.Account) error {
	if isStaffRole(actor.Role) {
		return nil
	}
	if actor.CustomerID == nil || *actor.CustomerID != acct.CustomerID {
		return domain.NewError(domain.CodeForbidden, "you do not have permission to access this bank account", domain.ErrForbidden)
	}
	return nil
}
