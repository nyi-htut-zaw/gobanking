package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/config"
	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/handler"
	"github.com/gobanking/backend/internal/repository"
	"github.com/gobanking/backend/internal/router"
	"github.com/gobanking/backend/internal/seed"
	"github.com/gobanking/backend/internal/service"
)

func main() {
	var logHandler slog.Handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	if os.Getenv("APP_ENV") == "production" {
		logHandler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	}
	slog.SetDefault(slog.New(logHandler))

	cfg, err := config.LoadFromEnv()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	startupCtx, startupCancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer startupCancel()

	pool, err := database.NewPool(startupCtx, database.PoolOptions{
		DatabaseURL:     cfg.DatabaseURL,
		MaxConns:        cfg.DBMaxConns,
		MinConns:        cfg.DBMinConns,
		MaxConnLifetime: cfg.DBMaxConnLifetime,
	})
	if err != nil {
		slog.Error("failed to initialize PostgreSQL pool", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if cfg.AutoMigrate {
		slog.Info("running embedded PostgreSQL schema migrations")
		if err := database.RunMigrations(startupCtx, pool); err != nil {
			slog.Error("database migration failed", "error", err)
			os.Exit(1)
		}
	}

	// Wire Clean Architecture layers: Repository -> Service -> Handler -> Router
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

	if cfg.AutoSeed {
		if err := seed.Run(startupCtx, seed.Dependencies{
			UserRepo:    userRepo,
			AuthSvc:     authSvc,
			CustomerSvc: customerSvc,
			AccountSvc:  accountSvc,
			TxSvc:       txSvc,
		}); err != nil {
			slog.Error("sample database seeding failed", "error", err)
			os.Exit(1)
		}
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

	srv := &http.Server{
		Addr:              ":" + cfg.HTTPPort,
		Handler:           engine,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("GoBanking API server listening",
			"addr", srv.Addr,
			"env", cfg.AppEnv,
			"swagger_url", "http://localhost:"+cfg.HTTPPort+"/swagger/index.html",
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("HTTP server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-sigCtx.Done()
	slog.Info("shutdown signal received, draining in-flight HTTP requests")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful HTTP shutdown failed", "error", err)
	}
	slog.Info("GoBanking API server stopped cleanly")
}
