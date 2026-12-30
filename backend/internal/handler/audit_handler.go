package handler

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

// AuditHandler exposes administrative audit log inspection endpoints.
type AuditHandler struct {
	auditSvc *service.AuditService
}

// NewAuditHandler constructs an AuditHandler.
func NewAuditHandler(auditSvc *service.AuditService) *AuditHandler {
	return &AuditHandler{auditSvc: auditSvc}
}

// List handles GET /api/v1/audit-logs.
func (h *AuditHandler) List(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	filter := domain.AuditFilter{
		EntityType: c.Query("entity_type"),
		Action:     c.Query("action"),
		Pagination: ParsePagination(c),
	}

	if rawActorID := c.Query("actor_user_id"); rawActorID != "" {
		parsed, err := uuid.Parse(rawActorID)
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid actor_user_id UUID", map[string]any{"actor_user_id": "must be a valid UUID"}))
			return
		}
		filter.ActorUserID = &parsed
	}

	if rawEntityID := c.Query("entity_id"); rawEntityID != "" {
		parsed, err := uuid.Parse(rawEntityID)
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid entity_id UUID", map[string]any{"entity_id": "must be a valid UUID"}))
			return
		}
		filter.EntityID = &parsed
	}

	if rawFrom := c.Query("from"); rawFrom != "" {
		parsed, err := time.Parse(time.RFC3339, rawFrom)
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid 'from' timestamp", map[string]any{"from": "must be RFC3339 format"}))
			return
		}
		filter.From = &parsed
	}

	if rawTo := c.Query("to"); rawTo != "" {
		parsed, err := time.Parse(time.RFC3339, rawTo)
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid 'to' timestamp", map[string]any{"to": "must be RFC3339 format"}))
			return
		}
		filter.To = &parsed
	}

	result, err := h.auditSvc.List(c.Request.Context(), actor, filter)
	if err != nil {
		RespondError(c, err)
		return
	}

	RespondOK(c, result)
}
