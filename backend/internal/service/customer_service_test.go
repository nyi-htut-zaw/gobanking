package service

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func setupServiceTestDB(t *testing.T) (*pgxpool.Pool, database.TxManager) {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:admin@localhost:5432/gobanking?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := database.NewPool(ctx, database.PoolOptions{DatabaseURL: dbURL, MaxConns: 25})
	if err != nil {
		if os.Getenv("TEST_DATABASE_URL") == "" {
			t.Skipf("skipping postgres integration test: %v", err)
		}
		t.Fatalf("connect test db: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	if err := database.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return pool, database.NewTxManager(pool)
}

func TestCustomerService_LifecycleRBACAndAuditTrail(t *testing.T) {
	_, txMgr := setupServiceTestDB(t)
	ctx := context.Background()

	auditRepo := repository.NewAuditRepository(txMgr)
	auditSvc := NewAuditService(auditRepo)
	userRepo := repository.NewUserRepository(txMgr)
	customerRepo := repository.NewCustomerRepository(txMgr)
	jwtMgr := auth.NewJWTManager("test-secret-for-customer-module-32b!!", "gobanking-api", time.Hour)
	authSvc := NewAuthService(txMgr, userRepo, auditSvc, jwtMgr)
	custSvc := NewCustomerService(txMgr, customerRepo, auditSvc)

	// Seed a TELLER user.
	tellerHash, _ := auth.HashPassword("TellerPass123!")
	tellerUser := &domain.User{
		Email:        "teller-cust-" + uuid.NewString() + "@example.com",
		PasswordHash: tellerHash,
		FullName:     "Teller One",
		Role:         domain.RoleTeller,
		IsActive:     true,
	}
	if err := userRepo.Create(ctx, tellerUser); err != nil {
		t.Fatalf("seed teller: %v", err)
	}
	tellerActor := domain.Actor{UserID: tellerUser.ID, Email: tellerUser.Email, Role: domain.RoleTeller}
	tellerCtx := domain.WithActor(ctx, tellerActor)

	// 1. Teller onboards a walk-in customer (defaults to PENDING KYC).
	walkInEmail := "walkin-" + uuid.NewString() + "@example.com"
	walkIn, err := custSvc.Create(tellerCtx, tellerActor, CreateCustomerInput{
		FirstName: "Elena",
		LastName:  "Rostova",
		Email:     walkInEmail,
		Phone:     "+15559870001",
		Address:   "450 Park Ave",
	})
	if err != nil {
		t.Fatalf("Create customer failed: %v", err)
	}
	if walkIn.KYCStatus != domain.KYCPending || walkIn.CustomerNumber == "" {
		t.Fatalf("expected PENDING KYC and generated customer_number, got %+v", walkIn)
	}

	// 2. Teller verifies KYC -> VERIFIED.
	verified, err := custSvc.UpdateKYCStatus(tellerCtx, tellerActor, walkIn.ID, domain.KYCVerified, "Passport verified in branch")
	if err != nil {
		t.Fatalf("UpdateKYCStatus failed: %v", err)
	}
	if verified.KYCStatus != domain.KYCVerified {
		t.Fatalf("expected VERIFIED, got %s", verified.KYCStatus)
	}

	// 3. Self-register a CUSTOMER user and enforce strict ownership isolation.
	regRes, err := authSvc.Register(ctx, RegisterInput{
		Email:     "selfcust-" + uuid.NewString() + "@example.com",
		Password:  "CustomerPass123!",
		FirstName: "Liam",
		LastName:  "Chen",
		Phone:     "+15559870002",
	})
	if err != nil {
		t.Fatalf("Register customer failed: %v", err)
	}
	custActor := domain.Actor{
		UserID:     regRes.User.ID,
		Email:      regRes.User.Email,
		Role:       domain.RoleCustomer,
		CustomerID: regRes.User.CustomerID,
	}
	custCtx := domain.WithActor(ctx, custActor)

	// CUSTOMER can view & update their own profile.
	myProf, err := custSvc.GetMyProfile(custCtx, custActor)
	if err != nil || myProf.ID != *custActor.CustomerID {
		t.Fatalf("GetMyProfile failed: %v", err)
	}
	updatedMe, err := custSvc.UpdateMyProfile(custCtx, custActor, UpdateMyProfileInput{
		Phone:   "+15559879999",
		Address: "99 Harbor Blvd",
	})
	if err != nil || updatedMe.Phone != "+15559879999" {
		t.Fatalf("UpdateMyProfile failed: %v", err)
	}

	// CUSTOMER CANNOT view another customer's profile, list all customers, or modify KYC.
	if _, err := custSvc.GetByID(custCtx, custActor, walkIn.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden viewing other customer, got %v", err)
	}
	if _, err := custSvc.List(custCtx, custActor, domain.CustomerFilter{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden listing customers as CUSTOMER, got %v", err)
	}
	if _, err := custSvc.UpdateKYCStatus(custCtx, custActor, myProf.ID, domain.KYCVerified, "self-approve"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden updating KYC as CUSTOMER, got %v", err)
	}

	// 4. Verify audit logs captured CUSTOMER_CREATED and CUSTOMER_KYC_UPDATED for walkIn.
	audits, err := auditRepo.List(ctx, domain.AuditFilter{
		EntityType: domain.EntityCustomer,
		EntityID:   &walkIn.ID,
		Pagination: domain.PaginationParams{Page: 1, PageSize: 10},
	})
	if err != nil {
		t.Fatalf("list customer audits: %v", err)
	}
	if audits.TotalCount < 2 {
		t.Fatalf("expected at least 2 audit records for walkIn customer, got %d", audits.TotalCount)
	}
}
