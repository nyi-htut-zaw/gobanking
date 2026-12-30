package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/handler"
	"github.com/gobanking/backend/internal/repository"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

func TestAuthAndRBACFlow_Integration(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:admin@localhost:5432/gobanking?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := database.NewPool(ctx, database.PoolOptions{DatabaseURL: dbURL, MaxConns: 5})
	if err != nil {
		if os.Getenv("TEST_DATABASE_URL") == "" {
			t.Skipf("skipping postgres integration test: %v", err)
		}
		t.Fatalf("connect db: %v", err)
	}
	defer pool.Close()

	if err := database.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	txMgr := database.NewTxManager(pool)
	auditRepo := repository.NewAuditRepository(txMgr)
	auditSvc := service.NewAuditService(auditRepo)
	userRepo := repository.NewUserRepository(txMgr)
	jwtMgr := auth.NewJWTManager("integration-test-jwt-secret-key-32-chars", "gobanking-api", time.Hour)
	authSvc := service.NewAuthService(txMgr, userRepo, auditSvc, jwtMgr)
	authHandler := handler.NewAuthHandler(authSvc)

	r := gin.New()
	r.Use(RequestContext(), CORS([]string{"http://localhost:5173"}))
	r.POST("/api/v1/auth/register", authHandler.Register)
	r.POST("/api/v1/auth/login", authHandler.Login)

	protected := r.Group("/api/v1")
	protected.Use(AuthRequired(jwtMgr, userRepo))
	protected.GET("/auth/me", authHandler.Me)

	adminGroup := protected.Group("/users")
	adminGroup.Use(RequireRoles(domain.RoleAdmin))
	adminGroup.GET("", authHandler.ListUsers)
	adminGroup.POST("", authHandler.CreateStaff)
	adminGroup.PATCH("/:id/status", authHandler.UpdateUserStatus)

	// 1. Self-register a CUSTOMER user and verify atomic customer profile creation.
	custEmail := "customer-" + uuid.NewString() + "@example.com"
	regBody, _ := json.Marshal(map[string]any{
		"email":      custEmail,
		"password":   "StrongPass123!",
		"first_name": "Maya",
		"last_name":  "Lin",
		"phone":      "+15551234567",
		"address":    "100 Market St",
	})
	wReg := httptest.NewRecorder()
	r.ServeHTTP(wReg, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(regBody)))
	if wReg.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", wReg.Code, wReg.Body.String())
	}

	var regResp struct {
		Data service.AuthResult `json:"data"`
	}
	if err := json.Unmarshal(wReg.Body.Bytes(), &regResp); err != nil {
		t.Fatalf("decode register resp: %v", err)
	}
	if regResp.Data.User.CustomerID == nil {
		t.Fatalf("expected non-nil customer_id on registered CUSTOMER")
	}
	custToken := regResp.Data.AccessToken

	// Duplicate registration must return 409 Conflict.
	wDup := httptest.NewRecorder()
	r.ServeHTTP(wDup, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(regBody)))
	if wDup.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate email, got %d", wDup.Code)
	}

	// 2. CUSTOMER accessing ADMIN endpoint /api/v1/users must receive 403 Forbidden.
	reqForbidden := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	reqForbidden.Header.Set("Authorization", "Bearer "+custToken)
	wForbidden := httptest.NewRecorder()
	r.ServeHTTP(wForbidden, reqForbidden)
	if wForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for CUSTOMER accessing /users, got %d", wForbidden.Code)
	}

	// 3. Seed an ADMIN directly, login via HTTP, create a TELLER, then deactivate the CUSTOMER and verify immediate token revocation.
	adminEmail := "admin-" + uuid.NewString() + "@example.com"
	adminHash, _ := auth.HashPassword("AdminPass123!")
	adminUser := &domain.User{
		Email:        adminEmail,
		PasswordHash: adminHash,
		FullName:     "Root Admin",
		Role:         domain.RoleAdmin,
		IsActive:     true,
	}
	if err := userRepo.Create(ctx, adminUser); err != nil {
		t.Fatalf("seed admin: %v", err)
	}

	loginBody, _ := json.Marshal(map[string]string{
		"email":    adminEmail,
		"password": "AdminPass123!",
	})
	wLogin := httptest.NewRecorder()
	r.ServeHTTP(wLogin, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody)))
	if wLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 on admin login, got %d: %s", wLogin.Code, wLogin.Body.String())
	}
	var loginResp struct {
		Data service.AuthResult `json:"data"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &loginResp)
	adminToken := loginResp.Data.AccessToken

	// Create TELLER staff user via ADMIN endpoint.
	tellerBody, _ := json.Marshal(map[string]string{
		"email":     "teller-" + uuid.NewString() + "@example.com",
		"password":  "TellerPass123!",
		"full_name": "Branch Teller",
		"role":      "TELLER",
	})
	reqCreateTeller := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(tellerBody))
	reqCreateTeller.Header.Set("Authorization", "Bearer "+adminToken)
	wCreateTeller := httptest.NewRecorder()
	r.ServeHTTP(wCreateTeller, reqCreateTeller)
	if wCreateTeller.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating TELLER, got %d: %s", wCreateTeller.Code, wCreateTeller.Body.String())
	}

	// Deactivate the registered CUSTOMER and verify their previously issued JWT is immediately rejected.
	deactBody := []byte(`{"is_active":false}`)
	reqDeact := httptest.NewRequest(http.MethodPatch, "/api/v1/users/"+regResp.Data.User.ID.String()+"/status", bytes.NewReader(deactBody))
	reqDeact.Header.Set("Authorization", "Bearer "+adminToken)
	wDeact := httptest.NewRecorder()
	r.ServeHTTP(wDeact, reqDeact)
	if wDeact.Code != http.StatusOK {
		t.Fatalf("expected 200 deactivating user, got %d: %s", wDeact.Code, wDeact.Body.String())
	}

	reqMeDeactivated := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	reqMeDeactivated.Header.Set("Authorization", "Bearer "+custToken)
	wMeDeactivated := httptest.NewRecorder()
	r.ServeHTTP(wMeDeactivated, reqMeDeactivated)
	if wMeDeactivated.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for deactivated user's JWT, got %d", wMeDeactivated.Code)
	}
}
