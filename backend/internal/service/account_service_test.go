package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

func TestAccountService_KYCGateOwnershipLifecycleAndBalanceReconciliation(t *testing.T) {
	_, txMgr := setupServiceTestDB(t)
	ctx := context.Background()

	auditRepo := repository.NewAuditRepository(txMgr)
	auditSvc := NewAuditService(auditRepo)
	userRepo := repository.NewUserRepository(txMgr)
	customerRepo := repository.NewCustomerRepository(txMgr)
	accountRepo := repository.NewAccountRepository(txMgr)
	jwtMgr := auth.NewJWTManager("test-secret-for-account-module-32b!!!", "gobanking-api", time.Hour)
	authSvc := NewAuthService(txMgr, userRepo, auditSvc, jwtMgr)
	custSvc := NewCustomerService(txMgr, customerRepo, auditSvc)
	acctSvc := NewAccountService(txMgr, accountRepo, customerRepo, auditSvc)

	// Seed TELLER.
	tellerHash, _ := auth.HashPassword("TellerPass123!")
	tellerUser := &domain.User{
		Email:        "teller-acct-" + uuid.NewString() + "@example.com",
		PasswordHash: tellerHash,
		FullName:     "Account Teller",
		Role:         domain.RoleTeller,
		IsActive:     true,
	}
	if err := userRepo.Create(ctx, tellerUser); err != nil {
		t.Fatalf("seed teller: %v", err)
	}
	tellerActor := domain.Actor{UserID: tellerUser.ID, Role: domain.RoleTeller}
	tellerCtx := domain.WithActor(ctx, tellerActor)

	// 1. Create PENDING KYC customer -> opening account MUST fail with ErrKYCRequired.
	pendingCust, err := custSvc.Create(tellerCtx, tellerActor, CreateCustomerInput{
		FirstName: "Noah",
		LastName:  "Vance",
		Email:     "noah-" + uuid.NewString() + "@example.com",
		Phone:     "+15550003333",
		KYCStatus: domain.KYCPending,
	})
	if err != nil {
		t.Fatalf("create pending customer: %v", err)
	}

	if _, err := acctSvc.OpenAccount(tellerCtx, tellerActor, OpenAccountInput{
		CustomerID:  &pendingCust.ID,
		AccountType: domain.AccountTypeChecking,
		Currency:    "USD",
	}); !errors.Is(err, domain.ErrKYCRequired) {
		t.Fatalf("expected ErrKYCRequired for PENDING KYC customer, got %v", err)
	}

	// Verify KYC -> OpenAccount now succeeds with BK-XXXXXXXXXXXX format and 0 minor balance.
	if _, err := custSvc.UpdateKYCStatus(tellerCtx, tellerActor, pendingCust.ID, domain.KYCVerified, "ID approved"); err != nil {
		t.Fatalf("verify kyc: %v", err)
	}
	noahAcct, err := acctSvc.OpenAccount(tellerCtx, tellerActor, OpenAccountInput{
		CustomerID:  &pendingCust.ID,
		AccountType: domain.AccountTypeChecking,
		Currency:    "USD",
	})
	if err != nil {
		t.Fatalf("OpenAccount after KYC verification failed: %v", err)
	}
	if !strings.HasPrefix(noahAcct.AccountNumber, "BK-") || noahAcct.BalanceMinor != 0 || noahAcct.BalanceFormatted != "0.00" {
		t.Fatalf("unexpected opened account: %+v", noahAcct)
	}

	// 2. Register a separate self-service CUSTOMER and verify strict ownership isolation.
	regCustomer, err := authSvc.Register(ctx, RegisterInput{
		Email:     "self-acct-" + uuid.NewString() + "@example.com",
		Password:  "CustomerPass123!",
		FirstName: "Sara",
		LastName:  "Kim",
		Phone:     "+15550004444",
	})
	if err != nil {
		t.Fatalf("register customer: %v", err)
	}
	saraActor := domain.Actor{
		UserID:     regCustomer.User.ID,
		Role:       domain.RoleCustomer,
		CustomerID: regCustomer.User.CustomerID,
	}
	saraCtx := domain.WithActor(ctx, saraActor)

	saraSavings, err := acctSvc.OpenAccount(saraCtx, saraActor, OpenAccountInput{
		AccountType: domain.AccountTypeSavings,
		Currency:    "USD",
	})
	if err != nil {
		t.Fatalf("Sara OpenAccount failed: %v", err)
	}

	// Sara CANNOT open an account for Noah, view Noah's account, or change account status.
	if _, err := acctSvc.OpenAccount(saraCtx, saraActor, OpenAccountInput{
		CustomerID:  &pendingCust.ID,
		AccountType: domain.AccountTypeChecking,
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden opening account for another customer, got %v", err)
	}
	if _, err := acctSvc.GetByID(saraCtx, saraActor, noahAcct.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden viewing another customer's account, got %v", err)
	}
	if _, err := acctSvc.UpdateStatus(saraCtx, saraActor, saraSavings.ID, domain.AccountStatusFrozen, "test"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden updating status as CUSTOMER, got %v", err)
	}

	// Sara's List call strictly returns only Sara's account.
	saraList, err := acctSvc.List(saraCtx, saraActor, domain.AccountFilter{})
	if err != nil || saraList.TotalCount != 1 || saraList.Items[0].ID != saraSavings.ID {
		t.Fatalf("expected strictly 1 account for Sara, got %+v (err=%v)", saraList, err)
	}

	// 3. Balance Summary reconciliation check on freshly opened account.
	summary, err := acctSvc.GetBalanceSummary(saraCtx, saraActor, saraSavings.ID)
	if err != nil {
		t.Fatalf("GetBalanceSummary failed: %v", err)
	}
	if !summary.IsReconciled || summary.BalanceMinor != 0 || summary.LedgerEntryCount != 0 {
		t.Fatalf("unexpected balance summary: %+v", summary)
	}

	// 4. Non-zero balance prevents closing; zero balance closes cleanly and becomes terminal.
	if _, err := accountRepo.UpdateBalance(ctx, noahAcct.ID, 2500); err != nil {
		t.Fatalf("seed non-zero balance: %v", err)
	}
	if _, err := acctSvc.UpdateStatus(tellerCtx, tellerActor, noahAcct.ID, domain.AccountStatusClosed, "attempt close with funds"); !errors.Is(err, domain.ErrAccountNonZeroBalance) {
		t.Fatalf("expected ErrAccountNonZeroBalance when closing funded account, got %v", err)
	}

	// Reset balance to 0, freeze -> active -> closed -> verify terminal state.
	_, _ = accountRepo.UpdateBalance(ctx, noahAcct.ID, 0)
	frozen, err := acctSvc.UpdateStatus(tellerCtx, tellerActor, noahAcct.ID, domain.AccountStatusFrozen, "compliance review")
	if err != nil || frozen.Status != domain.AccountStatusFrozen {
		t.Fatalf("freeze failed: %v", err)
	}
	closed, err := acctSvc.UpdateStatus(tellerCtx, tellerActor, noahAcct.ID, domain.AccountStatusClosed, "customer request")
	if err != nil || closed.Status != domain.AccountStatusClosed || closed.ClosedAt == nil {
		t.Fatalf("close failed: %v", err)
	}
	if _, err := acctSvc.UpdateStatus(tellerCtx, tellerActor, noahAcct.ID, domain.AccountStatusActive, "reopen"); !errors.Is(err, domain.ErrAccountClosed) {
		t.Fatalf("expected ErrAccountClosed reopening closed account, got %v", err)
	}
}
