package handler

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

const (
	HeaderIdempotencyKey     = "Idempotency-Key"
	HeaderIdempotentReplayed = "X-Idempotent-Replayed"
)

// TransactionHandler exposes deposit, withdrawal, fund transfer, transaction history, and ledger endpoints.
type TransactionHandler struct {
	txSvc *service.TransactionService
}

// NewTransactionHandler constructs a TransactionHandler.
func NewTransactionHandler(txSvc *service.TransactionService) *TransactionHandler {
	return &TransactionHandler{txSvc: txSvc}
}

type singleAccountTxRequest struct {
	IdempotencyKey string `json:"idempotency_key"`
	AccountID      string `json:"account_id"`
	AccountNumber  string `json:"account_number"`
	AmountMinor    *int64 `json:"amount_minor"`
	Amount         string `json:"amount"`
	Currency       string `json:"currency"`
	Description    string `json:"description"`
}

// Deposit handles POST /api/v1/transactions/deposit.
func (h *TransactionHandler) Deposit(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	var req singleAccountTxRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	acctID, err := parseOptionalUUID(req.AccountID, "account_id")
	if err != nil {
		RespondError(c, err)
		return
	}

	res, err := h.txSvc.Deposit(c.Request.Context(), actor, service.DepositInput{
		IdempotencyKey: extractIdempotencyKey(c, req.IdempotencyKey),
		AccountID:      acctID,
		AccountNumber:  req.AccountNumber,
		AmountMinor:    req.AmountMinor,
		AmountDecimal:  req.Amount,
		Currency:       req.Currency,
		Description:    req.Description,
	})
	if err != nil {
		RespondError(c, err)
		return
	}

	respondTransactionResult(c, res)
}

// Withdraw handles POST /api/v1/transactions/withdrawal.
func (h *TransactionHandler) Withdraw(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	var req singleAccountTxRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	acctID, err := parseOptionalUUID(req.AccountID, "account_id")
	if err != nil {
		RespondError(c, err)
		return
	}

	res, err := h.txSvc.Withdraw(c.Request.Context(), actor, service.WithdrawalInput{
		IdempotencyKey: extractIdempotencyKey(c, req.IdempotencyKey),
		AccountID:      acctID,
		AccountNumber:  req.AccountNumber,
		AmountMinor:    req.AmountMinor,
		AmountDecimal:  req.Amount,
		Currency:       req.Currency,
		Description:    req.Description,
	})
	if err != nil {
		RespondError(c, err)
		return
	}

	respondTransactionResult(c, res)
}

type transferRequest struct {
	IdempotencyKey           string `json:"idempotency_key"`
	SourceAccountID          string `json:"source_account_id"`
	SourceAccountNumber      string `json:"source_account_number"`
	DestinationAccountID     string `json:"destination_account_id"`
	DestinationAccountNumber string `json:"destination_account_number"`
	AmountMinor              *int64 `json:"amount_minor"`
	Amount                   string `json:"amount"`
	Currency                 string `json:"currency"`
	Description              string `json:"description"`
}

// Transfer handles POST /api/v1/transactions/transfer.
func (h *TransactionHandler) Transfer(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	var req transferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, domain.NewValidationError("invalid JSON request body", nil))
		return
	}

	srcID, err := parseOptionalUUID(req.SourceAccountID, "source_account_id")
	if err != nil {
		RespondError(c, err)
		return
	}
	dstID, err := parseOptionalUUID(req.DestinationAccountID, "destination_account_id")
	if err != nil {
		RespondError(c, err)
		return
	}

	res, err := h.txSvc.Transfer(c.Request.Context(), actor, service.TransferInput{
		IdempotencyKey:           extractIdempotencyKey(c, req.IdempotencyKey),
		SourceAccountID:          srcID,
		SourceAccountNumber:      req.SourceAccountNumber,
		DestinationAccountID:     dstID,
		DestinationAccountNumber: req.DestinationAccountNumber,
		AmountMinor:              req.AmountMinor,
		AmountDecimal:            req.Amount,
		Currency:                 req.Currency,
		Description:              req.Description,
	})
	if err != nil {
		RespondError(c, err)
		return
	}

	respondTransactionResult(c, res)
}

// GetByID handles GET /api/v1/transactions/:id.
func (h *TransactionHandler) GetByID(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid transaction id UUID", nil))
		return
	}

	txRec, err := h.txSvc.GetByID(c.Request.Context(), actor, id)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, txRec)
}

// List handles GET /api/v1/transactions and GET /api/v1/accounts/:id/transactions.
func (h *TransactionHandler) List(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}

	filter := domain.TransactionFilter{
		Search:     c.Query("search"),
		Pagination: ParsePagination(c),
	}

	// Support both path param /accounts/:id/transactions and query param ?account_id=...
	rawAccountID := strings.TrimSpace(c.Param("id"))
	if rawAccountID == "" {
		rawAccountID = strings.TrimSpace(c.Query("account_id"))
	}
	if rawAccountID != "" {
		parsed, err := uuid.Parse(rawAccountID)
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid account_id UUID", nil))
			return
		}
		filter.AccountID = &parsed
	}

	if rawCustID := strings.TrimSpace(c.Query("customer_id")); rawCustID != "" {
		parsed, err := uuid.Parse(rawCustID)
		if err != nil {
			RespondError(c, domain.NewValidationError("invalid customer_id UUID", nil))
			return
		}
		filter.CustomerID = &parsed
	}

	if rawType := strings.ToUpper(strings.TrimSpace(c.Query("type"))); rawType != "" {
		t := domain.TransactionType(rawType)
		if !t.IsValid() {
			RespondError(c, domain.NewValidationError("invalid transaction type filter", nil))
			return
		}
		filter.Type = &t
	}

	if rawStatus := strings.ToUpper(strings.TrimSpace(c.Query("status"))); rawStatus != "" {
		st := domain.TransactionStatus(rawStatus)
		if !st.IsValid() {
			RespondError(c, domain.NewValidationError("invalid transaction status filter", nil))
			return
		}
		filter.Status = &st
	}

	fromTime, toTime, err := parseDateRangeQuery(c)
	if err != nil {
		RespondError(c, err)
		return
	}
	filter.From = fromTime
	filter.To = toTime

	res, err := h.txSvc.List(c.Request.Context(), actor, filter)
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, res)
}

// ListAccountLedger handles GET /api/v1/accounts/:id/ledger.
func (h *TransactionHandler) ListAccountLedger(c *gin.Context) {
	actor, ok := RequireActor(c)
	if !ok {
		return
	}
	accountID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		RespondError(c, domain.NewValidationError("invalid account id UUID", nil))
		return
	}

	fromTime, toTime, err := parseDateRangeQuery(c)
	if err != nil {
		RespondError(c, err)
		return
	}

	res, err := h.txSvc.ListAccountLedger(c.Request.Context(), actor, accountID, fromTime, toTime, ParsePagination(c))
	if err != nil {
		RespondError(c, err)
		return
	}
	RespondOK(c, res)
}

func extractIdempotencyKey(c *gin.Context, fallbackBodyKey string) string {
	if h := strings.TrimSpace(c.GetHeader(HeaderIdempotencyKey)); h != "" {
		return h
	}
	return strings.TrimSpace(fallbackBodyKey)
}

func respondTransactionResult(c *gin.Context, res *service.TransactionExecutionResult) {
	if res.Replayed {
		c.Header(HeaderIdempotentReplayed, "true")
	} else {
		c.Header(HeaderIdempotentReplayed, "false")
	}
	RespondCreated(c, res.Transaction)
}

func parseOptionalUUID(raw string, fieldName string) (*uuid.UUID, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, domain.NewValidationError("invalid "+fieldName+" UUID", map[string]any{fieldName: "must be a valid UUID"})
	}
	return &parsed, nil
}

func parseDateRangeQuery(c *gin.Context) (*time.Time, *time.Time, error) {
	var fromTime, toTime *time.Time
	if rawFrom := strings.TrimSpace(c.Query("from")); rawFrom != "" {
		parsed, err := parseFlexibleTime(rawFrom, false)
		if err != nil {
			return nil, nil, domain.NewValidationError("invalid 'from' date/timestamp", map[string]any{"from": "use RFC3339 or YYYY-MM-DD"})
		}
		fromTime = &parsed
	}
	if rawTo := strings.TrimSpace(c.Query("to")); rawTo != "" {
		parsed, err := parseFlexibleTime(rawTo, true)
		if err != nil {
			return nil, nil, domain.NewValidationError("invalid 'to' date/timestamp", map[string]any{"to": "use RFC3339 or YYYY-MM-DD"})
		}
		toTime = &parsed
	}
	return fromTime, toTime, nil
}

func parseFlexibleTime(raw string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, err
	}
	if endOfDay {
		return d.Add(24*time.Hour - time.Nanosecond), nil
	}
	return d, nil
}
