package service

import (
	"context"
	"time"

	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/money"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

// ReportService generates role-scoped dashboards, daily volume trends, and account statements.
type ReportService struct {
	reportRepo  repository.ReportRepository
	accountRepo repository.AccountRepository
	txRepo      repository.TransactionRepository
}

// NewReportService constructs a ReportService.
func NewReportService(
	reportRepo repository.ReportRepository,
	accountRepo repository.AccountRepository,
	txRepo repository.TransactionRepository,
) *ReportService {
	return &ReportService{
		reportRepo:  reportRepo,
		accountRepo: accountRepo,
		txRepo:      txRepo,
	}
}

// GetDashboardSummary returns bank-wide KPIs for ADMIN/TELLER or personal KPIs for CUSTOMER principals.
func (s *ReportService) GetDashboardSummary(
	ctx context.Context,
	actor domain.Actor,
	currency string,
	windowDays int,
) (*domain.DashboardSummary, error) {
	normCur := money.NormalizeCurrency(currency)
	if normCur == "" {
		normCur = "USD"
	}
	if _, err := money.CurrencyExponent(normCur); err != nil {
		return nil, domain.NewValidationError("unsupported currency code", map[string]any{"currency": err.Error()})
	}

	if windowDays <= 0 {
		windowDays = 14
	}
	if windowDays > 90 {
		windowDays = 90
	}

	now := time.Now().UTC()
	startDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(windowDays - 1))

	var summary *domain.DashboardSummary
	var scopeCustomerID *uuid.UUID
	var err error

	if isStaffRole(actor.Role) {
		summary, err = s.reportRepo.GetBankSummaryKPIs(ctx, normCur, startDate)
	} else {
		if actor.CustomerID == nil {
			return nil, domain.NewError(domain.CodeForbidden, "customer profile not linked", domain.ErrForbidden)
		}
		scopeCustomerID = actor.CustomerID
		summary, err = s.reportRepo.GetCustomerSummaryKPIs(ctx, *actor.CustomerID, normCur, startDate)
	}
	if err != nil {
		return nil, err
	}

	points, err := s.reportRepo.GetDailyVolume(ctx, scopeCustomerID, normCur, startDate, now)
	if err != nil {
		return nil, err
	}

	recentPage, err := s.txRepo.List(ctx, domain.TransactionFilter{
		CustomerID: scopeCustomerID,
		Pagination: domain.PaginationParams{Page: 1, PageSize: 8},
	})
	if err != nil {
		return nil, err
	}

	summary.WindowDays = windowDays
	summary.DailyVolume = points
	summary.RecentTransactions = recentPage.Items
	summary.PopulateFormatted()
	return summary, nil
}

// GetDailyVolume returns daily aggregated deposits, withdrawals, and transfers across a bounded date range.
func (s *ReportService) GetDailyVolume(
	ctx context.Context,
	actor domain.Actor,
	currency string,
	from, to time.Time,
) ([]domain.DailyVolumePoint, error) {
	normCur := money.NormalizeCurrency(currency)
	if normCur == "" {
		normCur = "USD"
	}
	if _, err := money.CurrencyExponent(normCur); err != nil {
		return nil, domain.NewValidationError("unsupported currency code", map[string]any{"currency": err.Error()})
	}

	if to.Before(from) {
		return nil, domain.NewValidationError("'to' date must be on or after 'from' date", nil)
	}
	if to.Sub(from) > 366*24*time.Hour {
		return nil, domain.NewValidationError("daily volume report window cannot exceed 366 days", nil)
	}

	var scopeCustomerID *uuid.UUID
	if !isStaffRole(actor.Role) {
		if actor.CustomerID == nil {
			return nil, domain.NewError(domain.CodeForbidden, "customer profile not linked", domain.ErrForbidden)
		}
		scopeCustomerID = actor.CustomerID
	}

	return s.reportRepo.GetDailyVolume(ctx, scopeCustomerID, normCur, from, to)
}

// GetAccountStatement builds an itemized account statement over [from, to] with strict ownership enforcement.
func (s *ReportService) GetAccountStatement(
	ctx context.Context,
	actor domain.Actor,
	accountID uuid.UUID,
	from, to time.Time,
) (*domain.AccountStatement, error) {
	if to.Before(from) {
		return nil, domain.NewValidationError("'to' timestamp must be on or after 'from' timestamp", nil)
	}

	acct, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if err := enforceAccountReadAccess(actor, acct); err != nil {
		return nil, err
	}

	return s.reportRepo.GetAccountStatementEntries(ctx, acct, from, to)
}
