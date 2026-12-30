package handler

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

// AuthHandler handles registration, login, profile inspection, and staff user management.
type AuthHandler struct {
	authSvc *service.AuthService
}

// NewAuthHandler constructs an AuthHandler.
func NewAuthHandler(authSvc *service.AuthService) *AuthHandler {
	return &AuthHandler{authSvc: authSvc}
}

type registerRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	FullName    string `json:"full_name"`
	Phone       string `json:"phone"`
	Address     string `json:"address"`
	DateOfBirth string `json:"date_of_birth"`
}

// Register handles POST /api/v1/auth/register.
func (h *AuthHandler) Register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	var dob *time.Time
	if strings.TrimSpace(req.DateOfBirth) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(req.DateOfBirth))
		if err != nil {
			RespondError(c, domain.NewValidationError("date_of_birth must use YYYY-MM-DD format", map[string]any{"date_of_birth": "expected YYYY-MM-DD"}))
			return
		}
		dob = &parsed
	}

	res, err := h.authSvc.Register(c.Request.Context(), service.RegisterInput{
		Email:       req.Email,
		Password:    req.Password,
		FirstName:   req.FirstName,
		LastName:    req.LastName,
		FullName:    req.FullName,
		Phone:       req.Phone,
		Address:     req.Address,
		DateOfBirth: dob,
	})
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondCreated(c, res)
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Login handles POST /api/v1/auth/login.
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	res, err := h.authSvc.Login(c.Request.Context(), service.LoginInput{
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, res)
}

// Me handles GET /api/v1/auth/me.
func (h *AuthHandler) Me(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	user, err := h.authSvc.GetMe(c.Request.Context(), actor)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, user)
}

type createStaffRequest struct {
	Email    string      `json:"email"`
	Password string      `json:"password"`
	FullName string      `json:"full_name"`
	Role     domain.Role `json:"role"`
}

// CreateStaff handles POST /api/v1/users (ADMIN only).
func (h *AuthHandler) CreateStaff(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	var req createStaffRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	user, err := h.authSvc.CreateStaffUser(c.Request.Context(), actor, service.CreateStaffInput{
		Email:    req.Email,
		Password: req.Password,
		FullName: req.FullName,
		Role:     domain.Role(strings.ToUpper(strings.TrimSpace(string(req.Role)))),
	})
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondCreated(c, user)
}

type updateUserStatusRequest struct {
	IsActive *bool `json:"is_active"`
}

// UpdateUserStatus handles PATCH /api/v1/users/:id/status (ADMIN only).
func (h *AuthHandler) UpdateUserStatus(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	targetID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid user id UUID", nil))
		return
	}

	var req updateUserStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.IsActive == nil {
		RespondError(c, domain.NewValidationError("is_active boolean field is required", map[string]any{"is_active": "required"}))
		return
	}

	user, err := h.authSvc.UpdateUserStatus(c.Request.Context(), actor, targetID, *req.IsActive)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, user)
}

// ListUsers handles GET /api/v1/users (ADMIN only).
func (h *AuthHandler) ListUsers(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	filter := domain.UserFilter{
		Search:     c.Query("search"),
		Pagination: ParsePagination(c),
	}

	if rawRole := strings.ToUpper(strings.TrimSpace(c.Query("role"))); rawRole != "" {
		r := domain.Role(rawRole)
		if !r.IsValid() {
			RespondError(c, domain.NewValidationError("invalid role filter", map[string]any{"role": "must be ADMIN, TELLER, or CUSTOMER"}))
			return
		}
		filter.Role = &r
	}

	if rawActive := strings.TrimSpace(c.Query("is_active")); rawActive != "" {
		parsed, err := strconv.ParseBool(rawActive)
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid is_active boolean filter", nil))
			return
		}
		filter.IsActive = &parsed
	}

	res, err := h.authSvc.ListUsers(c.Request.Context(), actor, filter)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, res)
}
