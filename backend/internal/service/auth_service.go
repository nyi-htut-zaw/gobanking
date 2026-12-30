package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

// RegisterInput carries customer self-registration attributes.
type RegisterInput struct {
	Email       string
	Password    string
	FirstName   string
	LastName    string
	FullName    string
	Phone       string
	Address     string
	DateOfBirth *time.Time
}

// LoginInput carries credentials for JWT authentication.
type LoginInput struct {
	Email    string
	Password string
}

// CreateStaffInput carries attributes for ADMIN creation of TELLER or ADMIN accounts.
type CreateStaffInput struct {
	Email    string
	Password string
	FullName string
	Role     domain.Role
}

// AuthResult bundles an issued JWT access token with user profile details.
type AuthResult struct {
	AccessToken string      `json:"access_token"`
	TokenType   string      `json:"token_type"`
	ExpiresAt   time.Time   `json:"expires_at"`
	User        domain.User `json:"user"`
}

// AuthService orchestrates registration, login, and administrative user management.
type AuthService struct {
	txMgr    database.TxManager
	userRepo repository.UserRepository
	auditSvc *AuditService
	jwtMgr   *auth.JWTManager
}

// NewAuthService constructs an AuthService.
func NewAuthService(
	txMgr database.TxManager,
	userRepo repository.UserRepository,
	auditSvc *AuditService,
	jwtMgr *auth.JWTManager,
) *AuthService {
	return &AuthService{
		txMgr:    txMgr,
		userRepo: userRepo,
		auditSvc: auditSvc,
		jwtMgr:   jwtMgr,
	}
}

// Register creates a new CUSTOMER user and linked customer profile atomically in a single DB transaction.
func (s *AuthService) Register(ctx context.Context, input RegisterInput) (*AuthResult, error) {
	email, err := normalizeAndValidateEmail(input.Email)
	if err != nil {
		return nil, err
	}

	firstName := strings.TrimSpace(input.FirstName)
	lastName := strings.TrimSpace(input.LastName)
	fullName := strings.TrimSpace(input.FullName)

	if firstName == "" && lastName == "" && fullName != "" {
		parts := strings.Fields(fullName)
		firstName = parts[0]
		if len(parts) > 1 {
			lastName = strings.Join(parts[1:], " ")
		} else {
			lastName = "Customer"
		}
	}
	if fullName == "" {
		fullName = strings.TrimSpace(firstName + " " + lastName)
	}
	if firstName == "" || lastName == "" {
		return nil, domain.NewValidationError("first_name and last_name (or full_name) are required", map[string]any{
			"first_name": "required",
			"last_name":  "required",
		})
	}

	phone := strings.TrimSpace(input.Phone)
	if phone == "" {
		return nil, domain.NewValidationError("phone number is required", map[string]any{"phone": "required"})
	}

	passwordHash, err := auth.HashPassword(input.Password)
	if err != nil {
		return nil, domain.NewValidationError(err.Error(), map[string]any{"password": err.Error()})
	}

	var createdUser domain.User
	err = s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		user := domain.User{
			Email:        email,
			PasswordHash: passwordHash,
			FullName:     fullName,
			Role:         domain.RoleCustomer,
			IsActive:     true,
		}
		if err := s.userRepo.Create(txCtx, &user); err != nil {
			return err
		}

		cust := domain.Customer{
			UserID:      &user.ID,
			FirstName:   firstName,
			LastName:    lastName,
			Email:       email,
			Phone:       phone,
			DateOfBirth: input.DateOfBirth,
			Address:     strings.TrimSpace(input.Address),
			KYCStatus:   domain.KYCVerified,
			Status:      domain.CustomerStatusActive,
			CreatedBy:   &user.ID,
		}
		if err := s.userRepo.CreateLinkedCustomer(txCtx, &cust); err != nil {
			return err
		}

		user.CustomerID = &cust.ID
		role := user.Role
		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			ActorUserID: &user.ID,
			ActorRole:   &role,
			Action:      domain.AuditUserRegistered,
			EntityType:  domain.EntityUser,
			EntityID:    &user.ID,
			NewValues: map[string]any{
				"email":           user.Email,
				"role":            user.Role,
				"customer_id":     cust.ID,
				"customer_number": cust.CustomerNumber,
			},
		}); err != nil {
			return err
		}

		createdUser = user
		return nil
	})
	if err != nil {
		return nil, err
	}

	token, expiresAt, err := s.jwtMgr.GenerateToken(createdUser)
	if err != nil {
		return nil, err
	}

	return &AuthResult{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresAt:   expiresAt,
		User:        createdUser,
	}, nil
}

// Login authenticates credentials, records security audit events, and issues a signed JWT.
func (s *AuthService) Login(ctx context.Context, input LoginInput) (*AuthResult, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if email == "" || input.Password == "" {
		return nil, domain.NewValidationError("email and password are required", nil)
	}

	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			auth.ConsumeDummyVerify(input.Password)
			_ = s.auditSvc.Record(ctx, RecordAuditParams{
				Action:     domain.AuditUserLoginFailed,
				EntityType: domain.EntityUser,
				NewValues:  map[string]any{"email": email, "reason": "unknown_email"},
			})
			return nil, domain.NewError(domain.CodeUnauthorized, "invalid email or password", domain.ErrUnauthorized)
		}
		return nil, err
	}

	if err := auth.VerifyPassword(input.Password, user.PasswordHash); err != nil {
		role := user.Role
		_ = s.auditSvc.Record(ctx, RecordAuditParams{
			ActorUserID: &user.ID,
			ActorRole:   &role,
			Action:      domain.AuditUserLoginFailed,
			EntityType:  domain.EntityUser,
			EntityID:    &user.ID,
			NewValues:   map[string]any{"email": email, "reason": "invalid_password"},
		})
		return nil, domain.NewError(domain.CodeUnauthorized, "invalid email or password", domain.ErrUnauthorized)
	}

	if !user.IsActive {
		role := user.Role
		_ = s.auditSvc.Record(ctx, RecordAuditParams{
			ActorUserID: &user.ID,
			ActorRole:   &role,
			Action:      domain.AuditUserLoginFailed,
			EntityType:  domain.EntityUser,
			EntityID:    &user.ID,
			NewValues:   map[string]any{"email": email, "reason": "account_inactive"},
		})
		return nil, domain.NewError(domain.CodeForbidden, "user account is deactivated", domain.ErrForbidden)
	}

	now := time.Now().UTC()
	if err := s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		if err := s.userRepo.UpdateLastLogin(txCtx, user.ID, now); err != nil {
			return err
		}
		role := user.Role
		return s.auditSvc.Record(txCtx, RecordAuditParams{
			ActorUserID: &user.ID,
			ActorRole:   &role,
			Action:      domain.AuditUserLoginSuccess,
			EntityType:  domain.EntityUser,
			EntityID:    &user.ID,
			NewValues:   map[string]any{"last_login_at": now},
		})
	}); err != nil {
		return nil, err
	}
	user.LastLoginAt = &now

	token, expiresAt, err := s.jwtMgr.GenerateToken(*user)
	if err != nil {
		return nil, err
	}

	return &AuthResult{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresAt:   expiresAt,
		User:        *user,
	}, nil
}

// GetMe returns the authenticated user's current database state.
func (s *AuthService) GetMe(ctx context.Context, actor domain.Actor) (*domain.User, error) {
	user, err := s.userRepo.GetByID(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}
	if !user.IsActive {
		return nil, domain.NewError(domain.CodeForbidden, "user account is deactivated", domain.ErrForbidden)
	}
	return user, nil
}

// CreateStaffUser allows an ADMIN to provision TELLER or ADMIN staff accounts.
func (s *AuthService) CreateStaffUser(ctx context.Context, actor domain.Actor, input CreateStaffInput) (*domain.User, error) {
	if actor.Role != domain.RoleAdmin {
		return nil, domain.NewError(domain.CodeForbidden, "only ADMIN can create staff users", domain.ErrForbidden)
	}
	if input.Role != domain.RoleAdmin && input.Role != domain.RoleTeller {
		return nil, domain.NewValidationError("staff role must be ADMIN or TELLER", map[string]any{"role": "must be ADMIN or TELLER"})
	}

	email, err := normalizeAndValidateEmail(input.Email)
	if err != nil {
		return nil, err
	}
	fullName := strings.TrimSpace(input.FullName)
	if fullName == "" {
		return nil, domain.NewValidationError("full_name is required", map[string]any{"full_name": "required"})
	}
	passwordHash, err := auth.HashPassword(input.Password)
	if err != nil {
		return nil, domain.NewValidationError(err.Error(), map[string]any{"password": err.Error()})
	}

	var created domain.User
	err = s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		u := domain.User{
			Email:        email,
			PasswordHash: passwordHash,
			FullName:     fullName,
			Role:         input.Role,
			IsActive:     true,
		}
		if err := s.userRepo.Create(txCtx, &u); err != nil {
			return err
		}
		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditUserCreated,
			EntityType: domain.EntityUser,
			EntityID:   &u.ID,
			NewValues: map[string]any{
				"email":     u.Email,
				"full_name": u.FullName,
				"role":      u.Role,
			},
		}); err != nil {
			return err
		}
		created = u
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

// UpdateUserStatus activates or deactivates a user account (ADMIN only, self-deactivation prevented).
func (s *AuthService) UpdateUserStatus(ctx context.Context, actor domain.Actor, targetID uuid.UUID, isActive bool) (*domain.User, error) {
	if actor.Role != domain.RoleAdmin {
		return nil, domain.NewError(domain.CodeForbidden, "only ADMIN can modify user status", domain.ErrForbidden)
	}
	if actor.UserID == targetID && !isActive {
		return nil, domain.NewValidationError("administrators cannot deactivate their own account", nil)
	}

	var updated *domain.User
	err := s.txMgr.WithTx(ctx, func(txCtx context.Context) error {
		existing, err := s.userRepo.GetByID(txCtx, targetID)
		if err != nil {
			return err
		}
		after, err := s.userRepo.UpdateStatus(txCtx, targetID, isActive)
		if err != nil {
			return err
		}
		if err := s.auditSvc.Record(txCtx, RecordAuditParams{
			Action:     domain.AuditUserStatusChanged,
			EntityType: domain.EntityUser,
			EntityID:   &targetID,
			OldValues:  map[string]any{"is_active": existing.IsActive},
			NewValues:  map[string]any{"is_active": after.IsActive},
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

// ListUsers lists system users for administrative oversight.
func (s *AuthService) ListUsers(ctx context.Context, actor domain.Actor, filter domain.UserFilter) (domain.PaginatedResult[domain.User], error) {
	if actor.Role != domain.RoleAdmin {
		return domain.PaginatedResult[domain.User]{}, domain.NewError(domain.CodeForbidden, "only ADMIN can list users", domain.ErrForbidden)
	}
	return s.userRepo.List(ctx, filter)
}

func normalizeAndValidateEmail(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", domain.NewValidationError("email is required", map[string]any{"email": "required"})
	}
	parsed, err := mail.ParseAddress(trimmed)
	if err != nil || strings.ToLower(parsed.Address) != trimmed {
		return "", domain.NewValidationError("invalid email format", map[string]any{"email": "must be a valid email address"})
	}
	return trimmed, nil
}
