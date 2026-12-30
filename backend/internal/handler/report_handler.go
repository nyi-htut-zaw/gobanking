package handler

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

// ReportHandler serves dashboard KPI summaries, daily volume series, and itemized account statements.
type ReportHandler struct {
	reportSvc *service.ReportService
}

// NewReportHandler constructs a ReportHandler.
func NewReportHandler(reportSvc *service.ReportService) *ReportHandler {
	return &ReportHandler{reportSvc: reportSvc}
}

// DashboardSummary handles GET /api/v1/dashboard/summary.
func (h *ReportHandler) DashboardSummary(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	days, _ := strconv.Atoi(c.DefaultQuery("days", "14"))
	currency := c.DefaultQuery("currency", "USD")

	summary, err := h.reportSvc.GetDashboardSummary(c.Request.Context(), actor, currency, days)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, summary)
}

// DailyVolume handles GET /api/v1/reports/daily-volume.
func (h *ReportHandler) DailyVolume(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	now := time.Now().UTC()
	defaultStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -13)

	fromPtr, toPtr, err := parseDateRangeQuery(c)
	if err != nil {
		RespondError(c, err)
		return
	}

	from := defaultStart
	if fromPtr != nil {
		from = *fromPtr
	}
	to := now
	if toPtr != nil {
		to = *toPtr
	}

	points, err := h.reportSvc.GetDailyVolume(c.Request.Context(), actor, c.DefaultQuery("currency", "USD"), from, to)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, points)
}

// AccountStatement handles GET /api/v1/reports/account-statement/:accountId.
func (h *ReportHandler) AccountStatement(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	accountID, err := uuid.Parse(c.Param("accountId"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid accountId UUID", nil))
		return
	}

	fromPtr, toPtr, err := parseDateRangeQuery(c)
	if err != nil {
		RespondError(c, err)
		return
	}

	now := time.Now().UTC()
	from := now.AddDate(0, -1, 0)
	if fromPtr != nil {
		from = *fromPtr
	}
	to := now
	if toPtr != nil {
		to = *toPtr
	}

	stmt, err := h.reportSvc.GetAccountStatement(c.Request.Context(), actor, accountID, from, to)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, stmt)
}
