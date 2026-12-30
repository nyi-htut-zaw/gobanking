package handler

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

// AccountHandler exposes bank account management and balance reconciliation endpoints.
type AccountHandler struct {
	accountSvc *service.AccountService
}

// NewAccountHandler constructs an AccountHandler.
func NewAccountHandler(accountSvc *service.AccountService) *AccountHandler {
	return &AccountHandler{accountSvc: accountSvc}
}

type openAccountRequest struct {
	CustomerID  string `json:"customer_id"`
	AccountType string `json:"account_type"`
	Currency    string `json:"currency"`
}

// Open handles POST /api/v1/accounts.
func (h *AccountHandler) Open(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	var req openAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	var customerID *uuid.UUID
	if strings.TrimSpace(req.CustomerID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(req.CustomerID))
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid customer_id UUID", map[string]any{"customer_id": "must be a valid UUID"}))
			return
		}
		customerID = &parsed
	}

	acct, err := h.accountSvc.OpenAccount(c.Request.Context(), actor, service.OpenAccountInput{
		CustomerID:  customerID,
		AccountType: domain.AccountType(strings.ToUpper(strings.TrimSpace(req.AccountType))),
		Currency:    req.Currency,
	})
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondCreated(c, acct)
}

// List handles GET /api/v1/accounts.
func (h *AccountHandler) List(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	filter := domain.AccountFilter{
		Currency:   c.Query("currency"),
		Search:     c.Query("search"),
		Pagination: ParsePagination(c),
	}

	if rawCustID := strings.TrimSpace(c.Query("customer_id")); rawCustID != "" {
		parsed, err := uuid.Parse(rawCustID)
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid customer_id filter", nil))
			return
		}
		filter.CustomerID = &parsed
	}

	if rawType := strings.ToUpper(strings.TrimSpace(c.Query("account_type"))); rawType != "" {
		t := domain.AccountType(rawType)
		if !t.IsValid() {
			RespondError(c, domain.NewValidationError("invalid account_type filter", nil))
			return
		}
		filter.AccountType = &t
	}

	if rawStatus := strings.ToUpper(strings.TrimSpace(c.Query("status"))); rawStatus != "" {
		st := domain.AccountStatus(rawStatus)
		if !st.IsValid() {
			RespondError(c, domain.NewValidationError("invalid status filter", nil))
			return
		}
		filter.Status = &st
	}

	res, err := h.accountSvc.List(c.Request.Context(), actor, filter)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, res)
}

// GetByID handles GET /api/v1/accounts/:id.
func (h *AccountHandler) GetByID(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid account id UUID", nil))
		return
	}

	acct, err := h.accountSvc.GetByID(c.Request.Context(), actor, id)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, acct)
}

// GetBalance handles GET /api/v1/accounts/:id/balance.
func (h *AccountHandler) GetBalance(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid account id UUID", nil))
		return
	}

	summary, err := h.accountSvc.GetBalanceSummary(c.Request.Context(), actor, id)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, summary)
}

type updateAccountStatusRequest struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// UpdateStatus handles PATCH /api/v1/accounts/:id/status.
func (h *AccountHandler) UpdateStatus(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid account id UUID", nil))
		return
	}

	var req updateAccountStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	acct, err := h.accountSvc.UpdateStatus(
		c.Request.Context(),
		actor,
		id,
		domain.AccountStatus(strings.ToUpper(strings.TrimSpace(req.Status))),
		req.Reason,
	)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, acct)
}
