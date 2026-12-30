package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

type memoryAuditRepo struct {
	entries []domain.AuditLog
}

func (m *memoryAuditRepo) Create(_ context.Context, entry *domain.AuditLog) error {
	entry.ID = uuid.New()
	m.entries = append(m.entries, *entry)
	return nil
}

func (m *memoryAuditRepo) List(_ context.Context, filter domain.AuditFilter) (domain.PaginatedResult[domain.AuditLog], error) {
	page, pageSize, _, _ := filter.Pagination.Normalize()
	return domain.NewPaginatedResult(m.entries, int64(len(m.entries)), page, pageSize), nil
}

func TestAuditHandler_RBACAndValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := &memoryAuditRepo{}
	svc := service.NewAuditService(repo)
	h := NewAuditHandler(svc)

	adminID := uuid.New()
	ctxWithAdmin := domain.WithActor(
		domain.WithRequestMeta(context.Background(), domain.RequestMeta{RequestID: "req-1", IPAddress: "10.0.0.1"}),
		domain.Actor{UserID: adminID, Role: domain.RoleAdmin},
	)
	if err := svc.Record(ctxWithAdmin, service.RecordAuditParams{
		Action:     domain.AuditCustomerCreated,
		EntityType: domain.EntityCustomer,
		NewValues:  map[string]string{"customer_number": "CUST-001"},
	}); err != nil {
		t.Fatalf("Record failed: %v", err)
	}

	// 1. CUSTOMER role must receive 403 Forbidden.
	wForbidden := httptest.NewRecorder()
	cForbidden, _ := gin.CreateTestContext(wForbidden)
	reqForbidden := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	reqForbidden = reqForbidden.WithContext(domain.WithActor(reqForbidden.Context(), domain.Actor{
		UserID: uuid.New(),
		Role:   domain.RoleCustomer,
	}))
	cForbidden.Request = reqForbidden
	h.List(cForbidden)
	if wForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for CUSTOMER, got %d: %s", wForbidden.Code, wForbidden.Body.String())
	}

	// 2. Invalid UUID query parameter must receive 400 Bad Request.
	wBadUUID := httptest.NewRecorder()
	cBadUUID, _ := gin.CreateTestContext(wBadUUID)
	reqBadUUID := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs?entity_id=not-a-uuid", nil)
	reqBadUUID = reqBadUUID.WithContext(domain.WithActor(reqBadUUID.Context(), domain.Actor{
		UserID: adminID,
		Role:   domain.RoleAdmin,
	}))
	cBadUUID.Request = reqBadUUID
	h.List(cBadUUID)
	if wBadUUID.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid UUID filter, got %d", wBadUUID.Code)
	}

	// 3. ADMIN role receives 200 OK with recorded audit log.
	wOK := httptest.NewRecorder()
	cOK, _ := gin.CreateTestContext(wOK)
	reqOK := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs?page=1&page_size=10", nil)
	reqOK = reqOK.WithContext(domain.WithActor(reqOK.Context(), domain.Actor{
		UserID: adminID,
		Role:   domain.RoleAdmin,
	}))
	cOK.Request = reqOK
	h.List(cOK)
	if wOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for ADMIN, got %d: %s", wOK.Code, wOK.Body.String())
	}

	var resp struct {
		Data domain.PaginatedResult[domain.AuditLog] `json:"data"`
	}
	if err := json.Unmarshal(wOK.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Data.TotalCount != 1 || resp.Data.Items[0].Action != domain.AuditCustomerCreated {
		t.Fatalf("unexpected audit items: %+v", resp.Data)
	}
}
