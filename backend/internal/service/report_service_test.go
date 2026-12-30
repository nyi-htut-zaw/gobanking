package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/repository"
	"github.com/google/uuid"
)

func TestReportService_RoleScopedDashboardDailyVolumeAndAccountStatement(t *testing.T) {
	rig := setupTransactionTestRig(t)
	txMgr := rig.txMgr

	accountRepo := repository.NewAccountRepository(txMgr)
	txRepo := repository.NewTransactionRepository(txMgr)
	reportRepo := repository.NewReportRepository(txMgr)
	reportSvc := NewReportService(reportRepo, accountRepo, txRepo)

	ctxA := domain.WithActor(context.Background(), rig.custA)
	ctxB := domain.WithActor(context.Background(), rig.custB)
	ctxTeller := domain.WithActor(context.Background(), rig.teller)

	periodStart := time.Now().UTC().Add(-1 * time.Minute)

	// Execute known transactions for Alice & Bob:
	// 1. Alice deposits $800.00 (80000)
	// 2. Alice withdraws $125.00 (12500) -> balance 67500
	// 3. Alice transfers $200.00 (20000) to Bob -> Alice balance 47500, Bob balance 20000
	// 4. Bob deposits $300.00 (30000) -> Bob balance 50000
	if _, err := rig.txSvc.Deposit(ctxA, rig.custA, DepositInput{
		IdempotencyKey: "rep-dep-a-" + uuid.NewString(),
		AccountID:      &rig.acctA.ID,
		AmountDecimal:  "800.00",
	}); err != nil {
		t.Fatalf("Alice deposit: %v", err)
	}
	if _, err := rig.txSvc.Withdraw(ctxA, rig.custA, WithdrawalInput{
		IdempotencyKey: "rep-wd-a-" + uuid.NewString(),
		AccountID:      &rig.acctA.ID,
		AmountDecimal:  "125.00",
	}); err != nil {
		t.Fatalf("Alice withdraw: %v", err)
	}
	if _, err := rig.txSvc.Transfer(ctxA, rig.custA, TransferInput{
		IdempotencyKey:           "rep-tf-ab-" + uuid.NewString(),
		SourceAccountID:          &rig.acctA.ID,
		DestinationAccountNumber: rig.acctB.AccountNumber,
		AmountDecimal:            "200.00",
	}); err != nil {
		t.Fatalf("Alice->Bob transfer: %v", err)
	}
	if _, err := rig.txSvc.Deposit(ctxB, rig.custB, DepositInput{
		IdempotencyKey: "rep-dep-b-" + uuid.NewString(),
		AccountID:      &rig.acctB.ID,
		AmountDecimal:  "300.00",
	}); err != nil {
		t.Fatalf("Bob deposit: %v", err)
	}

	// 1. CUSTOMER dashboard for Alice must strictly reflect Alice's account balance ($475.00 = 47500)
	// and exclude Bob's standalone $300.00 deposit!
	aliceDash, err := reportSvc.GetDashboardSummary(ctxA, rig.custA, "USD", 7)
	if err != nil {
		t.Fatalf("Alice GetDashboardSummary: %v", err)
	}
	if aliceDash.Scope != "CUSTOMER" || aliceDash.TotalBalanceMinor != 47500 {
		t.Fatalf("expected CUSTOMER scope and 47500 balance for Alice, got %+v", aliceDash)
	}
	if aliceDash.TotalDepositsVolumeMinor != 80000 || aliceDash.TotalWithdrawalsVolumeMinor != 12500 || aliceDash.TotalTransfersVolumeMinor != 20000 {
		t.Fatalf("unexpected Alice volumes: dep=%d wd=%d tf=%d",
			aliceDash.TotalDepositsVolumeMinor, aliceDash.TotalWithdrawalsVolumeMinor, aliceDash.TotalTransfersVolumeMinor)
	}
	if len(aliceDash.DailyVolume) != 7 {
		t.Fatalf("expected 7 contiguous daily volume points, got %d", len(aliceDash.DailyVolume))
	}

	// 2. TELLER dashboard sees BANK_WIDE scope with >= Alice + Bob combined balances (47500 + 50000 = 97500).
	tellerDash, err := reportSvc.GetDashboardSummary(ctxTeller, rig.teller, "USD", 7)
	if err != nil {
		t.Fatalf("Teller GetDashboardSummary: %v", err)
	}
	if tellerDash.Scope != "BANK_WIDE" || tellerDash.TotalBalanceMinor < 97500 {
		t.Fatalf("unexpected bank-wide dashboard: %+v", tellerDash)
	}

	// 3. AccountStatement exact accounting identity: Opening + Credits - Debits == Closing.
	periodEnd := time.Now().UTC().Add(1 * time.Minute)
	stmtA, err := reportSvc.GetAccountStatement(ctxA, rig.custA, rig.acctA.ID, periodStart, periodEnd)
	if err != nil {
		t.Fatalf("Alice GetAccountStatement: %v", err)
	}
	if stmtA.OpeningBalanceMinor != 0 || stmtA.TotalCreditsMinor != 80000 || stmtA.TotalDebitsMinor != 32500 || stmtA.ClosingBalanceMinor != 47500 {
		t.Fatalf("unexpected statement numbers: %+v", stmtA)
	}
	if stmtA.OpeningBalanceMinor+stmtA.TotalCreditsMinor-stmtA.TotalDebitsMinor != stmtA.ClosingBalanceMinor {
		t.Fatalf("statement accounting identity violated")
	}

	// 4. Alice cannot fetch Bob's account statement.
	if _, err := reportSvc.GetAccountStatement(ctxA, rig.custA, rig.acctB.ID, periodStart, periodEnd); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden requesting peer customer's statement, got %v", err)
	}
}
