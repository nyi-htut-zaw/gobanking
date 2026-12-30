package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/domain"
)

// ErrorEnvelope is the standardized error payload returned across all REST endpoints.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody carries machine-readable and human-readable error details.
type ErrorBody struct {
	Code      domain.ErrorCode `json:"code"`
	Message   string           `json:"message"`
	Details   map[string]any   `json:"details,omitempty"`
	RequestID string           `json:"request_id,omitempty"`
}

// RespondOK writes a 200 OK JSON response.
func RespondOK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{"data": data})
}

// RespondCreated writes a 201 Created JSON response.
func RespondCreated(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

// RespondError maps typed domain errors and sentinels to HTTP status codes without leaking internal details.
func RespondError(c *gin.Context, err error) {
	meta := domain.RequestMetaFromContext(c.Request.Context())

	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		status := mapErrorCodeToStatus(appErr.Code)
		c.JSON(status, ErrorEnvelope{
			Error: ErrorBody{
				Code:      appErr.Code,
				Message:   appErr.Message,
				Details:   appErr.Details,
				RequestID: meta.RequestID,
			},
		})
		return
	}

	switch {
	case errors.Is(err, domain.ErrValidation), errors.Is(err, domain.ErrIdempotencyKeyRequired):
		c.JSON(http.StatusBadRequest, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeValidation, Message: err.Error(), RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrUnauthorized):
		c.JSON(http.StatusUnauthorized, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeUnauthorized, Message: "authentication required", RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrForbidden):
		c.JSON(http.StatusForbidden, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeForbidden, Message: "insufficient permissions", RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrNotFound):
		c.JSON(http.StatusNotFound, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeNotFound, Message: "requested resource was not found", RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrIdempotencyPayloadDiffer), errors.Is(err, domain.ErrAccountNonZeroBalance):
		c.JSON(http.StatusConflict, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeConflict, Message: err.Error(), RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrInsufficientFunds):
		c.JSON(http.StatusUnprocessableEntity, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeInsufficientFunds, Message: err.Error(), RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrAccountFrozen):
		c.JSON(http.StatusUnprocessableEntity, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeAccountFrozen, Message: err.Error(), RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrAccountClosed):
		c.JSON(http.StatusUnprocessableEntity, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeAccountClosed, Message: err.Error(), RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrCurrencyMismatch):
		c.JSON(http.StatusUnprocessableEntity, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeCurrencyMismatch, Message: err.Error(), RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrSameAccountTransfer):
		c.JSON(http.StatusUnprocessableEntity, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeSameAccountTransfer, Message: err.Error(), RequestID: meta.RequestID},
		})
	case errors.Is(err, domain.ErrKYCRequired):
		c.JSON(http.StatusUnprocessableEntity, ErrorEnvelope{
			Error: ErrorBody{Code: domain.CodeKYCRequired, Message: err.Error(), RequestID: meta.RequestID},
		})
	default:
		slog.Error("unhandled internal error", "error", err, "request_id", meta.RequestID, "path", c.FullPath())
		c.JSON(http.StatusInternalServerError, ErrorEnvelope{
			Error: ErrorBody{
				Code:      domain.CodeInternal,
				Message:   "an unexpected internal error occurred",
				RequestID: meta.RequestID,
			},
		})
	}
}

func mapErrorCodeToStatus(code domain.ErrorCode) int {
	switch code {
	case domain.CodeValidation, domain.CodeIdempotencyKeyRequired:
		return http.StatusBadRequest
	case domain.CodeUnauthorized:
		return http.StatusUnauthorized
	case domain.CodeForbidden:
		return http.StatusForbidden
	case domain.CodeNotFound:
		return http.StatusNotFound
	case domain.CodeConflict, domain.CodeIdempotencyPayloadDiffer, domain.CodeAccountNonZeroBalance:
		return http.StatusConflict
	case domain.CodeInsufficientFunds, domain.CodeAccountFrozen, domain.CodeAccountClosed,
		domain.CodeAccountInactive, domain.CodeCurrencyMismatch, domain.CodeSameAccountTransfer,
		domain.CodeKYCRequired, domain.CodeCustomerInactive:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ParsePagination extracts page and page_size query parameters cleanly.
func ParsePagination(c *gin.Context) domain.PaginationParams {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	return domain.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	}
}

// RequireActor extracts the authenticated Actor from request context or writes 401.
func RequireActor(c *gin.Context) (domain.Actor, bool) {
	actor, ok := domain.ActorFromContext(c.Request.Context())
	if !ok {
		RespondError(c, domain.NewError(domain.CodeUnauthorized, "authentication required", domain.ErrUnauthorized))
		return domain.Actor{}, false
	}
	return actor, true
}
