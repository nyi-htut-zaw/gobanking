package seed

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/repository"
	"github.com/gobanking/backend/internal/service"
)

// Dependencies groups repositories and services required for idempotent database seeding.
type Dependencies struct {
	UserRepo    repository.UserRepository
	AuthSvc     *service.AuthService
	CustomerSvc *service.CustomerService
	AccountSvc  *service.AccountService
	TxSvc       *service.TransactionService
}

// Run populates sample ADMIN, TELLER, and CUSTOMER accounts, bank accounts, and reconciled transactions.
// It is strictly idempotent: if admin@gobanking.local already exists, it exits cleanly without duplicating records.
func Run(ctx context.Context, deps Dependencies) error {
	const adminEmail = "admin@gobanking.local"
	if existing, err := deps.UserRepo.GetByEmail(ctx, adminEmail); err == nil && existing != nil {
		slog.Info("sample seed data already exists, skipping seed execution")
		return nil
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("check existing seed admin: %w", err)
	}

	slog.Info("seeding sample banking users, customers, accounts, and ledger transactions")

	// 1. Seed initial ADMIN account
	adminHash, err := auth.HashPassword("Admin@123456")
	if err != nil {
		return err
	}
	adminUser := &domain.User{
		Email:        adminEmail,
		PasswordHash: adminHash,
		FullName:     "Victoria Vance (System Admin)",
		Role:         domain.RoleAdmin,
		IsActive:     true,
	}
	if err := deps.UserRepo.Create(ctx, adminUser); err != nil {
		return fmt.Errorf("seed admin user: %w", err)
	}
	adminActor := domain.Actor{
		UserID:   adminUser.ID,
		Email:    adminUser.Email,
		FullName: adminUser.FullName,
		Role:     domain.RoleAdmin,
	}
	adminCtx := domain.WithActor(ctx, adminActor)

	// 2. Provision TELLER staff account through AuthService (creates audit trail)
	tellerUser, err := deps.AuthSvc.CreateStaffUser(adminCtx, adminActor, service.CreateStaffInput{
		Email:    "teller@gobanking.local",
		Password: "Teller@123456",
		FullName: "Marcus Holloway (Branch Teller)",
		Role:     domain.RoleTeller,
	})
	if err != nil {
		return fmt.Errorf("seed teller user: %w", err)
	}
	tellerActor := domain.Actor{
		UserID:   tellerUser.ID,
		Email:    tellerUser.Email,
		FullName: tellerUser.FullName,
		Role:     domain.RoleTeller,
	}
	tellerCtx := domain.WithActor(ctx, tellerActor)

	// 3. Register two active CUSTOMER principals (Alice & Bob) and one walk-in PENDING KYC customer (Clara)
	aliceReg, err := deps.AuthSvc.Register(ctx, service.RegisterInput{
		Email:     "alice@gobanking.local",
		Password:  "Customer@123456",
		FirstName: "Alice",
		LastName:  "Mercer",
		Phone:     "+1-555-010-1001",
		Address:   "742 Evergreen Terrace, Suite 4B, New York, NY",
	})
	if err != nil {
		return fmt.Errorf("seed customer Alice: %w", err)
	}

	bobReg, err := deps.AuthSvc.Register(ctx, service.RegisterInput{
		Email:     "bob@gobanking.local",
		Password:  "Customer@123456",
		FirstName: "Bob",
		LastName:  "Sterling",
		Phone:     "+1-555-010-2002",
		Address:   "1200 Market Street, Floor 9, San Francisco, CA",
	})
	if err != nil {
		return fmt.Errorf("seed customer Bob: %w", err)
	}

	if _, err := deps.CustomerSvc.Create(tellerCtx, tellerActor, service.CreateCustomerInput{
		FirstName: "Clara",
		LastName:  "Oswald",
		Email:     "clara.oswald@gobanking.local",
		Phone:     "+1-555-010-3003",
		Address:   "88 Beacon Hill Rd, Boston, MA",
		KYCStatus: domain.KYCPending,
	}); err != nil {
		return fmt.Errorf("seed walk-in pending customer Clara: %w", err)
	}

	// 4. Open Checking, Savings, and Business accounts
	aliceChecking, err := deps.AccountSvc.OpenAccount(tellerCtx, tellerActor, service.OpenAccountInput{
		CustomerID:  aliceReg.User.CustomerID,
		AccountType: domain.AccountTypeChecking,
		Currency:    "USD",
	})
	if err != nil {
		return fmt.Errorf("open Alice checking: %w", err)
	}

	aliceSavings, err := deps.AccountSvc.OpenAccount(tellerCtx, tellerActor, service.OpenAccountInput{
		CustomerID:  aliceReg.User.CustomerID,
		AccountType: domain.AccountTypeSavings,
		Currency:    "USD",
	})
	if err != nil {
		return fmt.Errorf("open Alice savings: %w", err)
	}

	bobChecking, err := deps.AccountSvc.OpenAccount(tellerCtx, tellerActor, service.OpenAccountInput{
		CustomerID:  bobReg.User.CustomerID,
		AccountType: domain.AccountTypeChecking,
		Currency:    "USD",
	})
	if err != nil {
		return fmt.Errorf("open Bob checking: %w", err)
	}

	bobBusiness, err := deps.AccountSvc.OpenAccount(tellerCtx, tellerActor, service.OpenAccountInput{
		CustomerID:  bobReg.User.CustomerID,
		AccountType: domain.AccountTypeBusiness,
		Currency:    "USD",
	})
	if err != nil {
		return fmt.Errorf("open Bob business: %w", err)
	}

	// 5. Execute realistic sample deposits, withdrawals, and fund transfers (100% double-entry reconciled)
	aliceActor := domain.Actor{
		UserID:     aliceReg.User.ID,
		Email:      aliceReg.User.Email,
		FullName:   aliceReg.User.FullName,
		Role:       domain.RoleCustomer,
		CustomerID: aliceReg.User.CustomerID,
	}
	aliceCtx := domain.WithActor(ctx, aliceActor)

	bobActor := domain.Actor{
		UserID:     bobReg.User.ID,
		Email:      bobReg.User.Email,
		FullName:   bobReg.User.FullName,
		Role:       domain.RoleCustomer,
		CustomerID: bobReg.User.CustomerID,
	}
	bobCtx := domain.WithActor(ctx, bobActor)

	if _, err := deps.TxSvc.Deposit(tellerCtx, tellerActor, service.DepositInput{
		IdempotencyKey: "seed-idem-deposit-alice-checking-01",
		AccountID:      &aliceChecking.ID,
		AmountDecimal:  "5250.00",
		Currency:       "USD",
		Description:    "Initial payroll direct deposit",
	}); err != nil {
		return err
	}

	if _, err := deps.TxSvc.Deposit(tellerCtx, tellerActor, service.DepositInput{
		IdempotencyKey: "seed-idem-deposit-alice-savings-01",
		AccountID:      &aliceSavings.ID,
		AmountDecimal:  "12000.00",
		Currency:       "USD",
		Description:    "Emergency reserve savings deposit",
	}); err != nil {
		return err
	}

	if _, err := deps.TxSvc.Deposit(tellerCtx, tellerActor, service.DepositInput{
		IdempotencyKey: "seed-idem-deposit-bob-checking-01",
		AccountID:      &bobChecking.ID,
		AmountDecimal:  "3400.50",
		Currency:       "USD",
		Description:    "Branch check deposit",
	}); err != nil {
		return err
	}

	if _, err := deps.TxSvc.Deposit(tellerCtx, tellerActor, service.DepositInput{
		IdempotencyKey: "seed-idem-deposit-bob-business-01",
		AccountID:      &bobBusiness.ID,
		AmountDecimal:  "28500.00",
		Currency:       "USD",
		Description:    "Client retainer wire settlement",
	}); err != nil {
		return err
	}

	if _, err := deps.TxSvc.Withdraw(aliceCtx, aliceActor, service.WithdrawalInput{
		IdempotencyKey: "seed-idem-withdraw-alice-checking-01",
		AccountID:      &aliceChecking.ID,
		AmountDecimal:  "240.75",
		Currency:       "USD",
		Description:    "ATM cash withdrawal",
	}); err != nil {
		return err
	}

	if _, err := deps.TxSvc.Transfer(aliceCtx, aliceActor, service.TransferInput{
		IdempotencyKey:           "seed-idem-transfer-alice-to-bob-01",
		SourceAccountID:          &aliceChecking.ID,
		DestinationAccountNumber: bobChecking.AccountNumber,
		AmountDecimal:            "650.00",
		Currency:                 "USD",
		Description:              "Consulting invoice #INV-2048",
	}); err != nil {
		return err
	}

	if _, err := deps.TxSvc.Transfer(bobCtx, bobActor, service.TransferInput{
		IdempotencyKey:           "seed-idem-transfer-bob-to-alice-01",
		SourceAccountID:          &bobBusiness.ID,
		DestinationAccountNumber: aliceSavings.AccountNumber,
		AmountDecimal:            "1500.00",
		Currency:                 "USD",
		Description:              "Quarterly dividend distribution",
	}); err != nil {
		return err
	}

	slog.Info("sample database seeding completed",
		"admin_email", adminEmail,
		"teller_email", tellerUser.Email,
		"alice_checking", aliceChecking.AccountNumber,
		"bob_checking", bobChecking.AccountNumber,
	)
	return nil
}
