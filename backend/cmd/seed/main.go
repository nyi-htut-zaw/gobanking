package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/config"
	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/repository"
	"github.com/gobanking/backend/internal/seed"
	"github.com/gobanking/backend/internal/service"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	cfg, err := config.LoadFromEnv()
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := database.NewPool(ctx, database.PoolOptions{
		DatabaseURL:     cfg.DatabaseURL,
		MaxConns:        cfg.DBMaxConns,
		MinConns:        cfg.DBMinConns,
		MaxConnLifetime: cfg.DBMaxConnLifetime,
	})
	if err != nil {
		slog.Error("failed to connect to PostgreSQL", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := database.RunMigrations(ctx, pool); err != nil {
		slog.Error("failed to apply database migrations", "error", err)
		os.Exit(1)
	}

	txMgr := database.NewTxManager(pool)
	auditRepo := repository.NewAuditRepository(txMgr)
	userRepo := repository.NewUserRepository(txMgr)
	customerRepo := repository.NewCustomerRepository(txMgr)
	accountRepo := repository.NewAccountRepository(txMgr)
	txRepo := repository.NewTransactionRepository(txMgr)
	idemRepo := repository.NewIdempotencyRepository(txMgr)

	jwtMgr := auth.NewJWTManager(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTExpiry)
	auditSvc := service.NewAuditService(auditRepo)
	authSvc := service.NewAuthService(txMgr, userRepo, auditSvc, jwtMgr)
	customerSvc := service.NewCustomerService(txMgr, customerRepo, auditSvc)
	accountSvc := service.NewAccountService(txMgr, accountRepo, customerRepo, auditSvc)
	txSvc := service.NewTransactionService(txMgr, accountRepo, txRepo, idemRepo, auditSvc)

	if err := seed.Run(ctx, seed.Dependencies{
		UserRepo:    userRepo,
		AuthSvc:     authSvc,
		CustomerSvc: customerSvc,
		AccountSvc:  accountSvc,
		TxSvc:       txSvc,
	}); err != nil {
		slog.Error("failed to seed sample data", "error", err)
		os.Exit(1)
	}
}
