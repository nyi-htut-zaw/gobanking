package router

import (
	"context"
	"io/fs"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gobanking/backend/docs"
	"github.com/gobanking/backend/internal/auth"
	"github.com/gobanking/backend/internal/config"
	"github.com/gobanking/backend/internal/domain"
	"github.com/gobanking/backend/internal/handler"
	"github.com/gobanking/backend/internal/middleware"
	"github.com/gobanking/backend/internal/repository"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Dependencies bundles all handlers, security primitives, and infrastructure needed by the Gin HTTP router.
type Dependencies struct {
	Config             *config.Config
	Pool               *pgxpool.Pool
	JWTManager         *auth.JWTManager
	UserRepo           repository.UserRepository
	AuthHandler        *handler.AuthHandler
	CustomerHandler    *handler.CustomerHandler
	AccountHandler     *handler.AccountHandler
	TransactionHandler *handler.TransactionHandler
	ReportHandler      *handler.ReportHandler
	AuditHandler       *handler.AuditHandler
}

// New constructs and configures the complete Gin engine with middlewares, Swagger/OpenAPI, and /api/v1 routes.
func New(deps Dependencies) *gin.Engine {
	if deps.Config.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(
		middleware.RequestContext(),
		middleware.CORS(deps.Config.CORSAllowedOrigins),
	)

	// Health & Readiness probes
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":    "ok",
			"service":   "gobanking-api",
			"timestamp": time.Now().UTC(),
		})
	})

	r.GET("/readyz", func(c *gin.Context) {
		pingCtx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := deps.Pool.Ping(pingCtx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status":   "unavailable",
				"database": "unreachable",
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"status":   "ready",
			"database": "connected",
		})
	})

	// OpenAPI 3.0 & Swagger UI documentation endpoints
	openAPIBytes, _ := fs.ReadFile(docs.Assets, "openapi.json")
	swaggerHTMLBytes, _ := fs.ReadFile(docs.Assets, "swagger.html")

	serveSpec := func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json; charset=utf-8", openAPIBytes)
	}
	serveSwaggerUI := func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", swaggerHTMLBytes)
	}

	r.GET("/openapi.json", serveSpec)
	r.GET("/swagger", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/swagger/index.html")
	})
	r.GET("/swagger/*any", func(c *gin.Context) {
		switch c.Param("any") {
		case "/doc.json", "/openapi.json":
			serveSpec(c)
		case "", "/", "/index.html":
			serveSwaggerUI(c)
		default:
			c.Status(http.StatusNotFound)
		}
	})

	// REST API v1
	v1 := r.Group("/api/v1")

	// Public Authentication endpoints
	authPublic := v1.Group("/auth")
	{
		authPublic.POST("/register", deps.AuthHandler.Register)
		authPublic.POST("/login", deps.AuthHandler.Login)
	}

	// Authenticated routes
	protected := v1.Group("")
	protected.Use(middleware.AuthRequired(deps.JWTManager, deps.UserRepo))
	{
		protected.GET("/auth/me", deps.AuthHandler.Me)

		// User administration (ADMIN only)
		users := protected.Group("/users")
		users.Use(middleware.RequireRoles(domain.RoleAdmin))
		{
			users.GET("", deps.AuthHandler.ListUsers)
			users.POST("", deps.AuthHandler.CreateStaff)
			users.PATCH("/:id/status", deps.AuthHandler.UpdateUserStatus)
		}

		// Customer management & self-service profile
		customers := protected.Group("/customers")
		{
			customers.GET("/me", deps.CustomerHandler.GetMe)
			customers.PUT("/me", deps.CustomerHandler.UpdateMe)
			customers.GET("/:id", deps.CustomerHandler.GetByID)

			staffCustomers := customers.Group("")
			staffCustomers.Use(middleware.RequireRoles(domain.RoleAdmin, domain.RoleTeller))
			{
				staffCustomers.GET("", deps.CustomerHandler.List)
				staffCustomers.POST("", deps.CustomerHandler.Create)
				staffCustomers.PUT("/:id", deps.CustomerHandler.Update)
				staffCustomers.PATCH("/:id/kyc", deps.CustomerHandler.UpdateKYC)
			}
		}

		// Bank Accounts & Balance Reconciliation
		accounts := protected.Group("/accounts")
		{
			accounts.POST("", deps.AccountHandler.Open)
			accounts.GET("", deps.AccountHandler.List)
			accounts.GET("/:id", deps.AccountHandler.GetByID)
			accounts.GET("/:id/balance", deps.AccountHandler.GetBalance)
			accounts.GET("/:id/transactions", deps.TransactionHandler.List)
			accounts.GET("/:id/ledger", deps.TransactionHandler.ListAccountLedger)
			accounts.PATCH("/:id/status",
				middleware.RequireRoles(domain.RoleAdmin, domain.RoleTeller),
				deps.AccountHandler.UpdateStatus,
			)
		}

		// Financial Transactions
		transactions := protected.Group("/transactions")
		{
			transactions.POST("/deposit", deps.TransactionHandler.Deposit)
			transactions.POST("/withdrawal", deps.TransactionHandler.Withdraw)
			transactions.POST("/transfer", deps.TransactionHandler.Transfer)
			transactions.GET("", deps.TransactionHandler.List)
			transactions.GET("/:id", deps.TransactionHandler.GetByID)
		}

		// Dashboard & Financial Reports
		protected.GET("/dashboard/summary", deps.ReportHandler.DashboardSummary)
		reports := protected.Group("/reports")
		{
			reports.GET("/daily-volume", deps.ReportHandler.DailyVolume)
			reports.GET("/account-statement/:accountId", deps.ReportHandler.AccountStatement)
		}

		// Immutable Audit Logs (ADMIN only)
		protected.GET("/audit-logs",
			middleware.RequireRoles(domain.RoleAdmin),
			deps.AuditHandler.List,
		)
	}

	return r
}
