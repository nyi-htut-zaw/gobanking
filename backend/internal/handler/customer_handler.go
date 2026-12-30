package handler

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

// CustomerHandler serves customer management and self-service profile endpoints.
type CustomerHandler struct {
	customerSvc *service.CustomerService
}

// NewCustomerHandler constructs a CustomerHandler.
func NewCustomerHandler(customerSvc *service.CustomerService) *CustomerHandler {
	return &CustomerHandler{customerSvc: customerSvc}
}

type createCustomerRequest struct {
	UserID      string `json:"user_id"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	DateOfBirth string `json:"date_of_birth"`
	Address     string `json:"address"`
	KYCStatus   string `json:"kyc_status"`
}

// Create handles POST /api/v1/customers.
func (h *CustomerHandler) Create(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	var req createCustomerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	var userID *uuid.UUID
	if strings.TrimSpace(req.UserID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(req.UserID))
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid user_id UUID", map[string]any{"user_id": "must be a valid UUID"}))
			return
		}
		userID = &parsed
	}

	dob, err := parseOptionalDate(req.DateOfBirth)
	if err != nil {
		RespondError(c, err)
		return
	}

	cust, err := h.customerSvc.Create(c.Request.Context(), actor, service.CreateCustomerInput{
		UserID:      userID,
		FirstName:   req.FirstName,
		LastName:    req.LastName,
		Email:       req.Email,
		Phone:       req.Phone,
		DateOfBirth: dob,
		Address:     req.Address,
		KYCStatus:   domain.KYCStatus(strings.ToUpper(strings.TrimSpace(req.KYCStatus))),
	})
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondCreated(c, cust)
}

// List handles GET /api/v1/customers.
func (h *CustomerHandler) List(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	filter := domain.CustomerFilter{
		Search:     c.Query("search"),
		Pagination: ParsePagination(c),
	}

	if rawKYC := strings.ToUpper(strings.TrimSpace(c.Query("kyc_status"))); rawKYC != "" {
		k := domain.KYCStatus(rawKYC)
		if !k.IsValid() {
			RespondError(c, domain.NewValidationError("invalid kyc_status filter", nil))
			return
		}
		filter.KYCStatus = &k
	}

	if rawStatus := strings.ToUpper(strings.TrimSpace(c.Query("status"))); rawStatus != "" {
		st := domain.CustomerStatus(rawStatus)
		if !st.IsValid() {
			RespondError(c, domain.NewValidationError("invalid status filter", nil))
			return
		}
		filter.Status = &st
	}

	res, err := h.customerSvc.List(c.Request.Context(), actor, filter)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, res)
}

// GetByID handles GET /api/v1/customers/:id.
func (h *CustomerHandler) GetByID(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid customer id UUID", nil))
		return
	}

	cust, err := h.customerSvc.GetByID(c.Request.Context(), actor, id)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, cust)
}

// GetMe handles GET /api/v1/customers/me.
func (h *CustomerHandler) GetMe(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	cust, err := h.customerSvc.GetMyProfile(c.Request.Context(), actor)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, cust)
}

type updateMyProfileRequest struct {
	Phone   string `json:"phone"`
	Address string `json:"address"`
}

// UpdateMe handles PUT /api/v1/customers/me.
func (h *CustomerHandler) UpdateMe(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	var req updateMyProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	cust, err := h.customerSvc.UpdateMyProfile(c.Request.Context(), actor, service.UpdateMyProfileInput{
		Phone:   req.Phone,
		Address: req.Address,
	})
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, cust)
}

type updateCustomerRequest struct {
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	DateOfBirth string `json:"date_of_birth"`
	Address     string `json:"address"`
	Status      string `json:"status"`
}

// Update handles PUT /api/v1/customers/:id.
func (h *CustomerHandler) Update(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid customer id UUID", nil))
		return
	}

	var req updateCustomerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	dob, err := parseOptionalDate(req.DateOfBirth)
	if err != nil {
		RespondError(c, err)
		return
	}

	cust, err := h.customerSvc.Update(c.Request.Context(), actor, id, service.UpdateCustomerInput{
		FirstName:   req.FirstName,
		LastName:    req.LastName,
		Email:       req.Email,
		Phone:       req.Phone,
		DateOfBirth: dob,
		Address:     req.Address,
		Status:      domain.CustomerStatus(strings.ToUpper(strings.TrimSpace(req.Status))),
	})
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, cust)
}

type updateKYCRequest struct {
	KYCStatus string `json:"kyc_status"`
	Notes     string `json:"notes"`
}

// UpdateKYC handles PATCH /api/v1/customers/:id/kyc.
func (h *CustomerHandler) UpdateKYC(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid customer id UUID", nil))
		return
	}

	var req updateKYCRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	cust, err := h.customerSvc.UpdateKYCStatus(
		c.Request.Context(),
		actor,
		id,
		domain.KYCStatus(strings.ToUpper(strings.TrimSpace(req.KYCStatus))),
		req.Notes,
	)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, cust)
}

func parseOptionalDate(raw string) (*time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return nil, domain.NewValidationError("date_of_birth must use YYYY-MM-DD format", map[string]any{"date_of_birth": "expected YYYY-MM-DD"})
	}
	return &parsed, nil
}
