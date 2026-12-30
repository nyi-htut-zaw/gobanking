package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

type txTestRig struct {
	txMgr   database.TxManager
	acctSvc *AccountService
	txSvc   *TransactionService
	custA   domain.Actor
	custB   domain.Actor
	teller  domain.Actor
	acctA   *domain.Account
	acctB   *domain.Account
}

func setupTransactionTestRig(t *testing.T) *txTestRig {
	t.Helper()
	_, txMgr := setupServiceTestDB(t)
	ctx := context.Background()

	auditRepo := repository.NewAuditRepository(txMgr)
	auditSvc := NewAuditService(auditRepo)
	userRepo := repository.NewUserRepository(txMgr)
	customerRepo := repository.NewCustomerRepository(txMgr)
	accountRepo := repository.NewAccountRepository(txMgr)
	txRepo := repository.NewTransactionRepository(txMgr)
	idemRepo := repository.NewIdempotencyRepository(txMgr)
	jwtMgr := auth.NewJWTManager("test-secret-for-transactions-module-32", "gobanking-api", time.Hour)

	authSvc := NewAuthService(txMgr, userRepo, auditSvc, jwtMgr)
	acctSvc := NewAccountService(txMgr, accountRepo, customerRepo, auditSvc)
	txSvc := NewTransactionService(txMgr, accountRepo, txRepo, idemRepo, auditSvc)

	// Seed Teller
	tellerHash, _ := auth.HashPassword("TellerPass123!")
	tellerUser := &domain.User{
		Email:        "teller-tx-" + uuid.NewString() + "@example.com",
		PasswordHash: tellerHash,
		FullName:     "Tx Teller",
		Role:         domain.RoleTeller,
		IsActive:     true,
	}
	if err := userRepo.Create(ctx, tellerUser); err != nil {
		t.Fatalf("seed teller: %v", err)
	}
	tellerActor := domain.Actor{UserID: tellerUser.ID, Role: domain.RoleTeller}

	// Register Customer A & open Account A
	regA, err := authSvc.Register(ctx, RegisterInput{
		Email:     "alice-tx-" + uuid.NewString() + "@example.com",
		Password:  "AlicePass123!",
		FirstName: "Alice",
		LastName:  "Mercer",
		Phone:     "+15551000001",
	})
	if err != nil {
		t.Fatalf("register Alice: %v", err)
	}
	actorA := domain.Actor{UserID: regA.User.ID, Role: domain.RoleCustomer, CustomerID: regA.User.CustomerID}
	acctA, err := acctSvc.OpenAccount(domain.WithActor(ctx, actorA), actorA, OpenAccountInput{
		AccountType: domain.AccountTypeChecking,
		Currency:    "USD",
	})
	if err != nil {
		t.Fatalf("open Account A: %v", err)
	}

	// Register Customer B & open Account B
	regB, err := authSvc.Register(ctx, RegisterInput{
		Email:     "bob-tx-" + uuid.NewString() + "@example.com",
		Password:  "BobPass123!",
		FirstName: "Bob",
		LastName:  "Sterling",
		Phone:     "+15551000002",
	})
	if err != nil {
		t.Fatalf("register Bob: %v", err)
	}
	actorB := domain.Actor{UserID: regB.User.ID, Role: domain.RoleCustomer, CustomerID: regB.User.CustomerID}
	acctB, err := acctSvc.OpenAccount(domain.WithActor(ctx, actorB), actorB, OpenAccountInput{
		AccountType: domain.AccountTypeChecking,
		Currency:    "USD",
	})
	if err != nil {
		t.Fatalf("open Account B: %v", err)
	}

	return &txTestRig{
		txMgr:   txMgr,
		acctSvc: acctSvc,
		txSvc:   txSvc,
		custA:   actorA,
		custB:   actorB,
		teller:  tellerActor,
		acctA:   acctA,
		acctB:   acctB,
	}
}

func TestTransactionService_DepositWithdrawOverdraftAndIdempotency(t *testing.T) {
	rig := setupTransactionTestRig(t)
	ctxA := domain.WithActor(context.Background(), rig.custA)
	ctxTeller := domain.WithActor(context.Background(), rig.teller)

	// 1. Concurrent duplicate Idempotency-Key test: 10 goroutines fire the same Deposit ($500.00).
	idemKey := "idem-dep-" + uuid.NewString()
	const dupWorkers = 10
	var wg sync.WaitGroup
	var freshCount, replayCount atomic.Int32
	errCh := make(chan error, dupWorkers)

	for i := 0; i < dupWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := rig.txSvc.Deposit(ctxA, rig.custA, DepositInput{
				IdempotencyKey: idemKey,
				AccountID:      &rig.acctA.ID,
				AmountDecimal:  "500.00",
				Currency:       "USD",
				Description:    "Payroll deposit",
			})
			if err != nil {
				errCh <- err
				return
			}
			if res.Replayed {
				replayCount.Add(1)
			} else {
				freshCount.Add(1)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent idempotent deposit error: %v", err)
	}
	if freshCount.Load() != 1 || replayCount.Load() != dupWorkers-1 {
		t.Fatalf("expected 1 fresh execution and %d replays, got fresh=%d replay=%d", dupWorkers-1, freshCount.Load(), replayCount.Load())
	}

	// Reusing the same Idempotency-Key with a DIFFERENT amount must fail with ErrIdempotencyPayloadDiffer.
	if _, err := rig.txSvc.Deposit(ctxA, rig.custA, DepositInput{
		IdempotencyKey: idemKey,
		AccountID:      &rig.acctA.ID,
		AmountDecimal:  "999.00",
		Currency:       "USD",
		Description:    "Payroll deposit",
	}); !errors.Is(err, domain.ErrIdempotencyPayloadDiffer) {
		t.Fatalf("expected ErrIdempotencyPayloadDiffer on mutated payload, got %v", err)
	}

	// Verify balance is strictly $500.00 (50000 minor units), NOT $5,000.00!
	bal, err := rig.acctSvc.GetBalanceSummary(ctxA, rig.custA, rig.acctA.ID)
	if err != nil {
		t.Fatalf("GetBalanceSummary: %v", err)
	}
	if bal.BalanceMinor != 50000 || !bal.IsReconciled || bal.LedgerEntryCount != 1 {
		t.Fatalf("expected 50000 reconciled balance with 1 ledger entry, got %+v", bal)
	}

	// 2. Withdraw $150.25 -> balance = $349.75 (34975); overdraft of $349.76 must fail with ErrInsufficientFunds.
	wMinor := int64(15025)
	_, err = rig.txSvc.Withdraw(ctxA, rig.custA, WithdrawalInput{
		IdempotencyKey: "idem-wd-" + uuid.NewString(),
		AccountID:      &rig.acctA.ID,
		AmountMinor:    &wMinor,
		Currency:       "USD",
	})
	if err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}

	overdraft := int64(34976)
	if _, err := rig.txSvc.Withdraw(ctxA, rig.custA, WithdrawalInput{
		IdempotencyKey: "idem-wd-over-" + uuid.NewString(),
		AccountID:      &rig.acctA.ID,
		AmountMinor:    &overdraft,
		Currency:       "USD",
	}); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("expected ErrInsufficientFunds, got %v", err)
	}

	// 3. Freezing the account blocks further deposits and withdrawals.
	if _, err := rig.acctSvc.UpdateStatus(ctxTeller, rig.teller, rig.acctA.ID, domain.AccountStatusFrozen, "security hold"); err != nil {
		t.Fatalf("freeze account: %v", err)
	}
	if _, err := rig.txSvc.Withdraw(ctxA, rig.custA, WithdrawalInput{
		IdempotencyKey: "idem-wd-frozen-" + uuid.NewString(),
		AccountID:      &rig.acctA.ID,
		AmountDecimal:  "10.00",
	}); !errors.Is(err, domain.ErrAccountFrozen) {
		t.Fatalf("expected ErrAccountFrozen, got %v", err)
	}
}

func TestTransactionService_ConcurrentOverdraftPrevention(t *testing.T) {
	rig := setupTransactionTestRig(t)
	ctxA := domain.WithActor(context.Background(), rig.custA)

	// Fund Account A with $100.00 (10000 minor units).
	if _, err := rig.txSvc.Deposit(ctxA, rig.custA, DepositInput{
		IdempotencyKey: "idem-seed-race-" + uuid.NewString(),
		AccountID:      &rig.acctA.ID,
		AmountDecimal:  "100.00",
	}); err != nil {
		t.Fatalf("seed deposit: %v", err)
	}

	// Launch 12 parallel goroutines each trying to withdraw $30.00 (3000 minor units).
	// Strictly 3 can succeed (9000 total); 9 MUST fail with ErrInsufficientFunds; final balance MUST be 1000 ($10.00).
	const racers = 12
	var wg sync.WaitGroup
	var succeeded, insufficient atomic.Int32
	errCh := make(chan error, racers)

	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := rig.txSvc.Withdraw(ctxA, rig.custA, WithdrawalInput{
				IdempotencyKey: "idem-race-wd-" + uuid.NewString(),
				AccountID:      &rig.acctA.ID,
				AmountDecimal:  "30.00",
			})
			if err == nil {
				succeeded.Add(1)
				return
			}
			if errors.Is(err, domain.ErrInsufficientFunds) {
				insufficient.Add(1)
				return
			}
			errCh <- err
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("unexpected race error: %v", err)
	}

	if succeeded.Load() != 3 || insufficient.Load() != 9 {
		t.Fatalf("expected 3 succeeded and 9 insufficient, got succeeded=%d insufficient=%d", succeeded.Load(), insufficient.Load())
	}

	bal, err := rig.acctSvc.GetBalanceSummary(ctxA, rig.custA, rig.acctA.ID)
	if err != nil {
		t.Fatalf("GetBalanceSummary: %v", err)
	}
	if bal.BalanceMinor != 1000 || !bal.IsReconciled {
		t.Fatalf("expected exact remaining balance 1000 ($10.00) and reconciled=true, got %+v", bal)
	}
}

func TestTransactionService_BidirectionalConcurrentTransfers_ZeroDeadlocksAndMoneyConservation(t *testing.T) {
	rig := setupTransactionTestRig(t)
	ctxA := domain.WithActor(context.Background(), rig.custA)
	ctxB := domain.WithActor(context.Background(), rig.custB)

	// Fund both Account A and Account B with $1,000.00 (100000 minor units each). Total money = 200000.
	if _, err := rig.txSvc.Deposit(ctxA, rig.custA, DepositInput{
		IdempotencyKey: "idem-init-a-" + uuid.NewString(),
		AccountID:      &rig.acctA.ID,
		AmountDecimal:  "1000.00",
	}); err != nil {
		t.Fatalf("seed A: %v", err)
	}
	if _, err := rig.txSvc.Deposit(ctxB, rig.custB, DepositInput{
		IdempotencyKey: "idem-init-b-" + uuid.NewString(),
		AccountID:      &rig.acctB.ID,
		AmountDecimal:  "1000.00",
	}); err != nil {
		t.Fatalf("seed B: %v", err)
	}

	// Customer A cannot transfer out of Customer B's account!
	if _, err := rig.txSvc.Transfer(ctxA, rig.custA, TransferInput{
		IdempotencyKey:           "idem-unauth-tf-" + uuid.NewString(),
		SourceAccountID:          &rig.acctB.ID,
		DestinationAccountNumber: rig.acctA.AccountNumber,
		AmountDecimal:            "10.00",
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden transferring from another customer's account, got %v", err)
	}

	// Fire 8 concurrent A->B transfers of $25.00 (2500) and 8 concurrent B->A transfers of $40.00 (4000).
	const perDirection = 8
	var wg sync.WaitGroup
	errCh := make(chan error, perDirection*2)
	var sampleTransferID atomic.Value

	for i := 0; i < perDirection; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			res, err := rig.txSvc.Transfer(ctxA, rig.custA, TransferInput{
				IdempotencyKey:           "idem-ab-" + uuid.NewString(),
				SourceAccountID:          &rig.acctA.ID,
				DestinationAccountNumber: rig.acctB.AccountNumber,
				AmountDecimal:            "25.00",
				Description:              "A to B payment",
			})
			if err != nil {
				errCh <- err
				return
			}
			sampleTransferID.Store(res.Transaction.ID)
		}()
		go func() {
			defer wg.Done()
			_, err := rig.txSvc.Transfer(ctxB, rig.custB, TransferInput{
				IdempotencyKey:           "idem-ba-" + uuid.NewString(),
				SourceAccountID:          &rig.acctB.ID,
				DestinationAccountNumber: rig.acctA.AccountNumber,
				AmountDecimal:            "40.00",
				Description:              "B to A payment",
			})
			if err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent bidirectional transfer failed (deadlock or tx error): %v", err)
	}

	// Verify conservation of money and exact expected balances:
	// A: 100000 - (8 * 2500) + (8 * 4000) = 112000 ($1,120.00)
	// B: 100000 + (8 * 2500) - (8 * 4000) =  88000 ($880.00)
	balA, err := rig.acctSvc.GetBalanceSummary(ctxA, rig.custA, rig.acctA.ID)
	if err != nil {
		t.Fatalf("GetBalanceSummary A: %v", err)
	}
	balB, err := rig.acctSvc.GetBalanceSummary(ctxB, rig.custB, rig.acctB.ID)
	if err != nil {
		t.Fatalf("GetBalanceSummary B: %v", err)
	}

	if balA.BalanceMinor != 112000 || !balA.IsReconciled || balA.LedgerEntryCount != 17 {
		t.Fatalf("unexpected Account A balance summary: %+v", balA)
	}
	if balB.BalanceMinor != 88000 || !balB.IsReconciled || balB.LedgerEntryCount != 17 {
		t.Fatalf("unexpected Account B balance summary: %+v", balB)
	}
	if balA.BalanceMinor+balB.BalanceMinor != 200000 {
		t.Fatalf("money conservation violated: %d + %d != 200000", balA.BalanceMinor, balB.BalanceMinor)
	}

	// Verify peer balance privacy: Alice viewing a transfer sees strictly her 1 ledger entry, while Teller sees both.
	txID := sampleTransferID.Load().(uuid.UUID)
	aliceView, err := rig.txSvc.GetByID(ctxA, rig.custA, txID)
	if err != nil {
		t.Fatalf("Alice GetByID transfer: %v", err)
	}
	if len(aliceView.LedgerEntries) != 1 || aliceView.LedgerEntries[0].AccountID != rig.acctA.ID {
		t.Fatalf("expected Alice to see strictly her own 1 ledger entry, got %+v", aliceView.LedgerEntries)
	}

	tellerView, err := rig.txSvc.GetByID(domain.WithActor(context.Background(), rig.teller), rig.teller, txID)
	if err != nil {
		t.Fatalf("Teller GetByID transfer: %v", err)
	}
	if len(tellerView.LedgerEntries) != 2 {
		t.Fatalf("expected Teller to see both DEBIT and CREDIT ledger entries, got %d", len(tellerView.LedgerEntries))
	}
}
