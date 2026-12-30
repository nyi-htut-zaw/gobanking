package service

import (
	"context"
	"strings"
	"time"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

// CreateCustomerInput carries fields for staff-initiated customer creation.
type CreateCustomerInput struct {
	UserID      *uuid.UUID
	FirstName   string
	LastName    string
	Email       string
	Phone       string
	DateOfBirth *time.Time
	Address     string
	KYCStatus   domain.KYCStatus
}

// UpdateCustomerInput carries fields for staff-initiated customer updates.
type UpdateCustomerInput struct {
	FirstName   string
	LastName    string
	Email       string
	Phone       string
	DateOfBirth *time.Time
	Address     string
	Status      domain.CustomerStatus
}

// UpdateMyProfileInput carries self-service mutable contact fields for CUSTOMER principals.
type UpdateMyProfileInput struct {
	Phone   string
	Address string
}

// CustomerService enforces business rules, RBAC, and audit logging for customer profiles.
type CustomerService struct {
	txMgr        database.TxManager
	customerRepo repository.CustomerRepository
	auditSvc     *AuditService
}

// NewCustomerService constructs a CustomerService.
func NewCustomerService(
	txMgr database.TxManager,
	customerRepo repository.CustomerRepository,
	auditSvc *AuditService,
) *CustomerService {
	return &CustomerService{
		txMgr:        txMgr,
		customerRepo: customerRepo,
		auditSvc:     auditSvc,
	}
}

// Create creates a new customer record (restricted to ADMIN and TELLER).
func (s *CustomerService) Create(ctx context.Context, actor domain.Actor, input CreateCustomerInput) (*domain.Customer, error) {
	if !isStaffRole(actor.Role) {
		return nil, domain.NewError(domain.CodeForbidden, "only ADMIN or TELLER can onboard customers", domain.ErrForbidden)
	}

	firstName := strings.TrimSpace(input.FirstName)
	lastName := strings.TrimSpace(input.LastName)
	phone := strings.TrimSpace(input.Phone)
	if firstName == "" || lastName == "" || phone == "" {
		return nil, domain.NewValidationError("first_name, last_name, and phone are required", map[string]any{
			"first_name": "required",
			"last_name":  "required",
			"phone":      "required",
		})
	}

	email, err := normalizeAndValidateEmail(input.Email)
	if err != nil {
		return nil, err
	}

	kyc := input.KYCStatus
	if kyc == "" {
		kyc = domain.KYCPending
	}
	if !kyc.IsValid() {
		return nil, domain.NewValidationError("invalid kyc_status", map[string]any{"kyc_status": "must be PENDING, VERIFIED, or REJECTED"})
	}

	var created domain.Customer
	err = s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		creatorID := actor.UserID
		cust := domain.Customer{
			UserID:      input.UserID,
			FirstName:   firstName,
			LastName:    lastName,
			Email:       email,
			Phone:       phone,
			DateOfBirth: input.DateOfBirth,
			Address:     strings.TrimSpace(input.Address),
			KYCStatus:   kyc,
			Status:      domain.CustomerStatusActive,
			CreatedBy:   &creatorID,
		}
		if err := s.customerRepo.Create(txCtx, &cust); err != nil {
			return err
		}
		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditCustomerCreated,
			EntityType: domain.EntityCustomer,
			EntityID:   &cust.ID,
			NewValues:  cust,
		}); err != nil {
			return err
		}
		created = cust
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

// GetByID fetches a customer profile, enforcing ownership when called by a CUSTOMER principal.
func (s *CustomerService) GetByID(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.Customer, error) {
	if !isStaffRole(actor.Role) {
		if actor.CustomerID == nil || *actor.CustomerID != id {
			return nil, domain.NewError(domain.CodeForbidden, "customers can only access their own profile", domain.ErrForbidden)
		}
	}
	return s.customerRepo.GetByID(ctx, id)
}

// GetMyProfile retrieves the customer profile linked to the authenticated user.
func (s *CustomerService) GetMyProfile(ctx context.Context, actor domain.Actor) (*domain.Customer, error) {
	return s.customerRepo.GetByUserID(ctx, actor.UserID)
}

// UpdateMyProfile lets an authenticated customer update their own contact details.
func (s *CustomerService) UpdateMyProfile(ctx context.Context, actor domain.Actor, input UpdateMyProfileInput) (*domain.Customer, error) {
	phone := strings.TrimSpace(input.Phone)
	if phone == "" {
		return nil, domain.NewValidationError("phone is required", map[string]any{"phone": "required"})
	}

	var updated *domain.Customer
	err := s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		existing, err := s.customerRepo.GetByUserID(txCtx, actor.UserID)
		if err != nil {
			return err
		}
		beforeSnapshot := *existing

		existing.Phone = phone
		existing.Address = strings.TrimSpace(input.Address)
		if err := s.customerRepo.Update(txCtx, existing); err != nil {
			return err
		}

		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditCustomerUpdated,
			EntityType: domain.EntityCustomer,
			EntityID:   &existing.ID,
			OldValues:  beforeSnapshot,
			NewValues:  existing,
		}); err != nil {
			return err
		}
		updated = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// Update allows ADMIN or TELLER staff to update full customer profile details and operational status.
func (s *CustomerService) Update(ctx context.Context, actor domain.Actor, id uuid.UUID, input UpdateCustomerInput) (*domain.Customer, error) {
	if !isStaffRole(actor.Role) {
		return nil, domain.NewError(domain.CodeForbidden, "only ADMIN or TELLER can modify customer records", domain.ErrForbidden)
	}

	firstName := strings.TrimSpace(input.FirstName)
	lastName := strings.TrimSpace(input.LastName)
	phone := strings.TrimSpace(input.Phone)
	if firstName == "" || lastName == "" || phone == "" {
		return nil, domain.NewValidationError("first_name, last_name, and phone are required", nil)
	}
	email, err := normalizeAndValidateEmail(input.Email)
	if err != nil {
		return nil, err
	}

	var updated *domain.Customer
	err = s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		existing, err := s.customerRepo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		beforeSnapshot := *existing

		targetStatus := input.Status
		if targetStatus == "" {
			targetStatus = existing.Status
		}
		if !targetStatus.IsValid() {
			return domain.NewValidationError("invalid customer status", map[string]any{"status": "must be ACTIVE, SUSPENDED, or CLOSED"})
		}

		existing.FirstName = firstName
		existing.LastName = lastName
		existing.Email = email
		existing.Phone = phone
		existing.DateOfBirth = input.DateOfBirth
		existing.Address = strings.TrimSpace(input.Address)
		existing.Status = targetStatus

		if err := s.customerRepo.Update(txCtx, existing); err != nil {
			return err
		}
		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditCustomerUpdated,
			EntityType: domain.EntityCustomer,
			EntityID:   &existing.ID,
			OldValues:  beforeSnapshot,
			NewValues:  existing,
		}); err != nil {
			return err
		}
		updated = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// UpdateKYCStatus transitions a customer's KYC verification status (restricted to ADMIN and TELLER).
func (s *CustomerService) UpdateKYCStatus(ctx context.Context, actor domain.Actor, id uuid.UUID, kycStatus domain.KYCStatus, notes string) (*domain.Customer, error) {
	if !isStaffRole(actor.Role) {
		return nil, domain.NewError(domain.CodeForbidden, "only ADMIN or TELLER can verify customer KYC", domain.ErrForbidden)
	}
	if !kycStatus.IsValid() {
		return nil, domain.NewValidationError("invalid kyc_status", map[string]any{"kyc_status": "must be PENDING, VERIFIED, or REJECTED"})
	}

	var updated *domain.Customer
	err := s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		existing, err := s.customerRepo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		after, err := s.customerRepo.UpdateKYCStatus(txCtx, id, kycStatus)
		if err != nil {
			return err
		}
		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditCustomerKYCUpdated,
			EntityType: domain.EntityCustomer,
			EntityID:   &id,
			OldValues:  map[string]any{"kyc_status": existing.KYCStatus},
			NewValues:  map[string]any{"kyc_status": after.KYCStatus, "notes": strings.TrimSpace(notes)},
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

// List returns paginated customers (restricted to ADMIN and TELLER).
func (s *CustomerService) List(ctx context.Context, actor domain.Actor, filter domain.CustomerFilter) (domain.PaginatedResult[domain.Customer], error) {
	if !isStaffRole(actor.Role) {
		return domain.PaginatedResult[domain.Customer]{}, domain.NewError(domain.CodeForbidden, "only ADMIN or TELLER can list all customers", domain.ErrForbidden)
	}
	return s.customerRepo.List(ctx, filter)
}

func isStaffRole(role domain.Role) bool {
	return role == domain.RoleAdmin || role == domain.RoleTeller
}
