package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/config"
	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/handler"
	"github.com/gobanking/backend/internal/repository"
	"github.com/gobanking/backend/internal/router"
	"github.com/gobanking/backend/internal/seed"
	"github.com/gobanking/backend/internal/service"
	"github.com/google/uuid"
)

func TestFullBackendRESTAPI_SeedSwaggerTransactionsAndReports_E2E(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:admin@localhost:5432/gobanking?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := database.NewPool(ctx, database.PoolOptions{DatabaseURL: dbURL, MaxConns: 15})
	if err != nil {
		if os.Getenv("TEST_DATABASE_URL") == "" {
			t.Skipf("skipping E2E integration test: %v", err)
		}
		t.Fatalf("connect db: %v", err)
	}
	defer pool.Close()

	if err := database.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	cfg := &config.Config{
		AppEnv:             "test",
		HTTPPort:           "8080",
		DatabaseURL:        dbURL,
		JWTSecret:          "e2e-test-jwt-secret-key-with-at-least-32-chars",
		JWTIssuer:          "gobanking-api",
		JWTExpiry:          time.Hour,
		CORSAllowedOrigins: []string{"http://localhost:5173"},
	}

	txMgr := database.NewTxManager(pool)
	auditRepo := repository.NewAuditRepository(txMgr)
	userRepo := repository.NewUserRepository(txMgr)
	customerRepo := repository.NewCustomerRepository(txMgr)
	accountRepo := repository.NewAccountRepository(txMgr)
	txRepo := repository.NewTransactionRepository(txMgr)
	idemRepo := repository.NewIdempotencyRepository(txMgr)
	reportRepo := repository.NewReportRepository(txMgr)

	jwtMgr := auth.NewJWTManager(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTExpiry)
	auditSvc := service.NewAuditService(auditRepo)
	authSvc := service.NewAuthService(txMgr, userRepo, auditSvc, jwtMgr)
	customerSvc := service.NewCustomerService(txMgr, customerRepo, auditSvc)
	accountSvc := service.NewAccountService(txMgr, accountRepo, customerRepo, auditSvc)
	txSvc := service.NewTransactionService(txMgr, accountRepo, txRepo, idemRepo, auditSvc)
	reportSvc := service.NewReportService(reportRepo, accountRepo, txRepo)

	seedDeps := seed.Dependencies{
		UserRepo:    userRepo,
		AuthSvc:     authSvc,
		CustomerSvc: customerSvc,
		AccountSvc:  accountSvc,
		TxSvc:       txSvc,
	}
	// Run seeder twice to prove idempotency!
	if err := seed.Run(ctx, seedDeps); err != nil {
		t.Fatalf("first seed.Run failed: %v", err)
	}
	if err := seed.Run(ctx, seedDeps); err != nil {
		t.Fatalf("second idempotent seed.Run failed: %v", err)
	}

	engine := router.New(router.Dependencies{
		Config:             cfg,
		Pool:               pool,
		JWTManager:         jwtMgr,
		UserRepo:           userRepo,
		AuthHandler:        handler.NewAuthHandler(authSvc),
		CustomerHandler:    handler.NewCustomerHandler(customerSvc),
		AccountHandler:     handler.NewAccountHandler(accountSvc),
		TransactionHandler: handler.NewTransactionHandler(txSvc),
		ReportHandler:      handler.NewReportHandler(reportSvc),
		AuditHandler:       handler.NewAuditHandler(auditSvc),
	})

	// 1. Health, Readiness, and Swagger/OpenAPI endpoints
	for _, path := range []string{"/healthz", "/readyz", "/openapi.json", "/swagger/index.html"} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d", path, w.Code)
		}
	}

	// 2. Login as seeded Alice (CUSTOMER) and Admin (ADMIN)
	aliceToken := loginViaHTTP(t, engine, "alice@gobanking.local", "Customer@123456")
	adminToken := loginViaHTTP(t, engine, "admin@gobanking.local", "Admin@123456")

	// 3. List Alice's seeded accounts & Bob's accounts (via Admin)
	wAliceAccts := doJSONRequest(engine, http.MethodGet, "/api/v1/accounts", aliceToken, "", nil)
	if wAliceAccts.Code != http.StatusOK {
		t.Fatalf("list Alice accounts failed: %d %s", wAliceAccts.Code, wAliceAccts.Body.String())
	}
	var aliceAcctsResp struct {
		Data domain.PaginatedResult[domain.Account] `json:"data"`
	}
	_ = json.Unmarshal(wAliceAccts.Body.Bytes(), &aliceAcctsResp)
	if len(aliceAcctsResp.Data.Items) < 2 {
		t.Fatalf("expected at least 2 seeded accounts for Alice, got %d", len(aliceAcctsResp.Data.Items))
	}
	aliceAcct := aliceAcctsResp.Data.Items[0]

	// 4. Execute HTTP Deposit with Idempotency-Key & verify immediate replay header X-Idempotent-Replayed: true!
	depIdemKey := "http-e2e-dep-" + uuid.NewString()
	depPayload := map[string]any{
		"account_id":  aliceAcct.ID.String(),
		"amount":      "175.25",
		"currency":    "USD",
		"description": "HTTP E2E mobile check deposit",
	}
	wDep1 := doJSONRequest(engine, http.MethodPost, "/api/v1/transactions/deposit", aliceToken, depIdemKey, depPayload)
	if wDep1.Code != http.StatusCreated || wDep1.Header().Get("X-Idempotent-Replayed") != "false" {
		t.Fatalf("first deposit expected 201 & replayed=false, got %d (replayed=%s): %s",
			wDep1.Code, wDep1.Header().Get("X-Idempotent-Replayed"), wDep1.Body.String())
	}

	wDep2 := doJSONRequest(engine, http.MethodPost, "/api/v1/transactions/deposit", aliceToken, depIdemKey, depPayload)
	if wDep2.Code != http.StatusCreated || wDep2.Header().Get("X-Idempotent-Replayed") != "true" {
		t.Fatalf("replayed deposit expected 201 & replayed=true, got %d (replayed=%s)",
			wDep2.Code, wDep2.Header().Get("X-Idempotent-Replayed"))
	}

	// 5. Verify balance reconciliation, statement, dashboard, and Admin audit logs over HTTP
	wBal := doJSONRequest(engine, http.MethodGet, "/api/v1/accounts/"+aliceAcct.ID.String()+"/balance", aliceToken, "", nil)
	if wBal.Code != http.StatusOK || !strings.Contains(wBal.Body.String(), `"is_reconciled":true`) {
		t.Fatalf("balance reconciliation expected is_reconciled:true, got %d: %s", wBal.Code, wBal.Body.String())
	}

	wStmt := doJSONRequest(engine, http.MethodGet, "/api/v1/reports/account-statement/"+aliceAcct.ID.String(), aliceToken, "", nil)
	if wStmt.Code != http.StatusOK {
		t.Fatalf("statement expected 200, got %d: %s", wStmt.Code, wStmt.Body.String())
	}

	wDash := doJSONRequest(engine, http.MethodGet, "/api/v1/dashboard/summary?days=14", adminToken, "", nil)
	if wDash.Code != http.StatusOK || !strings.Contains(wDash.Body.String(), `"scope":"BANK_WIDE"`) {
		t.Fatalf("admin dashboard expected BANK_WIDE, got %d: %s", wDash.Code, wDash.Body.String())
	}

	wAudits := doJSONRequest(engine, http.MethodGet, "/api/v1/audit-logs?page=1&page_size=15", adminToken, "", nil)
	if wAudits.Code != http.StatusOK {
		t.Fatalf("admin audit-logs expected 200, got %d: %s", wAudits.Code, wAudits.Body.String())
	}
}

func loginViaHTTP(t *testing.T, engine *gin.Engine, email, password string) string {
	t.Helper()
	w := doJSONRequest(engine, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email":    email,
		"password": password,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("login(%s) failed: %d %s", email, w.Code, w.Body.String())
	}
	var resp struct {
		Data service.AuthResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal login response: %v", err)
	}
	return resp.Data.AccessToken
}

func doJSONRequest(engine *gin.Engine, method, path, token, idemKey string, body any) *httptest.ResponseRecorder {
	var bodyReader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		bodyReader = bytes.NewReader(b)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, bodyReader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}
