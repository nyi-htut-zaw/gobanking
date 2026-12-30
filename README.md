# GoBanking — Banking Transaction Management System

An enterprise-grade **Banking Transaction Management System** built with **Go (Gin + pgx/v5)**, **PostgreSQL**, and **React + TypeScript + Material UI**, following a strict clean layered architecture (`Handler → Service → Repository → PostgreSQL`).

---

## Core Engineering Guarantees

- **Zero Floating-Point Monetary Calculations**: All monetary balances, amounts, and aggregations are stored and computed strictly as **64-bit integer minor units** (`BIGINT` in PostgreSQL, `int64` / `money.Amount` in Go, and `BigInt`-backed string parsers in TypeScript). `float32`, `float64`, SQL `REAL`/`DOUBLE PRECISION`, and JS `parseFloat` are never used for currency arithmetic.
- **Dual-Layer Negative Balance Prevention**:
  1. Application service acquires a pessimistic `SELECT ... FOR UPDATE` row lock inside an ACID transaction before validating `balance_minor >= amount_minor`.
  2. PostgreSQL enforces `CONSTRAINT chk_accounts_non_negative_balance CHECK (balance_minor >= 0)` and `chk_ledger_balance_transition` on every balance mutation.
- **Deadlock-Free ACID Fund Transfers**: Multi-account transfers lock participating account rows in **canonical ascending UUID order** (`WHERE a.id IN ($1, $2) ORDER BY a.id ASC FOR UPDATE OF a`), eliminating AB-BA deadlocks under concurrent bidirectional transfers (`A -> B` simultaneous with `B -> A`).
- **Stripe-Style Atomic Idempotency**: Financial mutation endpoints (`deposit`, `withdrawal`, `transfer`) require an `Idempotency-Key` header. Concurrent duplicate requests serialize via `SELECT pg_advisory_xact_lock(hashtext($1))`; identical retries replay the original response (`X-Idempotent-Replayed: true`) without double-charging, while mutated payloads reusing a key fail with `409 Conflict`.
- **Tamper-Evident Double-Entry Ledger & Audit Trail**: Every financial transaction writes immutable `ledger_entries` (`balance_before_minor`, `amount_minor`, `entry_type`, `balance_after_minor`) and `audit_logs` within the **same PostgreSQL transaction**. Database triggers (`prevent_append_only_mutation()`) reject `UPDATE` and `DELETE` on `ledger_entries` and `audit_logs`.

---

## Project Structure

```text
go-banking/
├── backend/
│   ├── cmd/
│   │   ├── api/main.go               # HTTP server bootstrap & graceful SIGINT/SIGTERM shutdown
│   │   └── seed/main.go              # Standalone idempotent database seeder CLI
│   ├── docs/                         # Embedded OpenAPI 3.0.3 spec & Swagger UI
│   ├── internal/
│   │   ├── auth/                     # bcrypt hashing & HS256 JWT manager
│   │   ├── config/                   # Environment config loader & validation
│   │   ├── database/                 # pgxpool, DBTX interface, context TxManager, embedded migrator
│   │   ├── domain/                   # Domain entities, RBAC principals, generic pagination, AppError
│   │   ├── handler/                  # Gin HTTP handlers, DTO parsing, standardized error mapping
│   │   ├── middleware/               # X-Request-ID, slog logger, panic recovery, CORS, JWT, RBAC
│   │   ├── money/                    # Exact int64 minor-unit arithmetic & fixed-point parser/formatter
│   │   ├── repository/               # Parameterized pgx SQL repositories
│   │   ├── router/                   # /api/v1 route wiring, health probes, and /swagger mount
│   │   ├── seed/                     # Domain-driven sample data seeder
│   │   └── service/                  # Business workflows & ACID transaction orchestration
│   ├── migrations/                   # SQL schema migrations (.up.sql / .down.sql)
│   ├── tests/integration/            # Full-stack REST API end-to-end integration tests
│   └── Dockerfile
├── frontend/
│   ├── src/
│   │   ├── api/client.ts             # Typed REST client with JWT & Idempotency-Key support
│   │   ├── components/AppLayout.tsx  # Role-adaptive Material UI navigation shell
│   │   ├── context/AuthContext.tsx   # Authentication & RBAC session context
│   │   ├── pages/                    # Login, Register, Dashboard, Accounts, Transactions,
│   │   │                             # Customers, Profile, Statements/Reports, AuditLogs, Users
│   │   ├── types/banking.ts          # Strict TypeScript API contracts
│   │   └── utils/money.ts            # Pure string/BigInt minor-unit conversion & Vitest suite
│   ├── nginx.conf
│   └── Dockerfile
└── docker-compose.yml
```

---

## Important Go Concepts Demonstrated

1. **`DBTX` Implicit Interface Polymorphism & Context Transaction Propagation (`internal/database`)**:
   - Repositories execute SQL against a 3-method `DBTX` interface (`Exec`, `Query`, `QueryRow`) satisfied implicitly by both `*pgxpool.Pool` and `pgx.Tx`.
   - `PgTxManager.WithTx` stores active transactions in `context.Context` using an unexported zero-size struct key (`type txContextKey struct{}`) and uses `defer` with `recover()` to guarantee rollback on error or panic.
2. **Error Wrapping & Inspection (`errors.Is` / `errors.As`)**:
   - `*domain.AppError` implements `Unwrap() error`, allowing services to attach structured domain codes while letting `handler.RespondError` match sentinel causes (`ErrInsufficientFunds`, `ErrAccountFrozen`, `ErrForbidden`) cleanly.
3. **Go Generics (`domain.PaginatedResult[T any]`)**:
   - Provides compile-time type safety across paginated repositories (`User`, `Customer`, `Account`, `Transaction`, `LedgerEntry`, `AuditLog`) while guaranteeing empty slices serialize to `[]` rather than `null`.
4. **Embedded Assets (`//go:embed`)**:
   - SQL migrations (`migrations/*.sql`) and OpenAPI/Swagger documentation (`docs/openapi.json`, `docs/swagger.html`) compile directly into the binary so deployments require zero external static files.
5. **Concurrency Synchronization & Graceful Shutdown**:
   - Multi-goroutine integration tests (`sync.WaitGroup`, `sync/atomic`) verify zero negative balances and zero deadlocks under parallel contention against PostgreSQL.
   - `signal.NotifyContext` coordinates clean HTTP connection draining via `http.Server.Shutdown`.

---

## Seeded Demo Credentials

When `AUTO_SEED=true` (enabled by default in `docker-compose.yml`) or after running `go run ./cmd/seed`, the following accounts are ready to sign in (also available as one-click chips on the Login screen):

| Role | Email | Password | Capabilities |
| :--- | :--- | :--- | :--- |
| **ADMIN** | `admin@gobanking.local` | `Admin@123456` | Full bank access, user/staff management, audit logs, customers, accounts, transactions, reports |
| **TELLER** | `teller@gobanking.local` | `Teller@123456` | Customer onboarding, KYC verification, account management, over-the-counter transactions, reports |
| **CUSTOMER** | `alice@gobanking.local` | `Customer@123456` | Personal dashboard, Checking & Savings accounts, self-service deposits/withdrawals/transfers, statements |
| **CUSTOMER** | `bob@gobanking.local` | `Customer@123456` | Personal dashboard, Checking & Business accounts, peer transfers, ledger statements |

*(A walk-in customer `clara.oswald@gobanking.local` is also seeded with `PENDING` KYC to demonstrate teller KYC review.)*

---

## Quick Start — Run Directly From Source Code (Windows / VS Code / Antigravity)

You can run the entire stack (**PostgreSQL + Go Gin API + React Vite UI**) directly from source code without Docker:

### Option A: One-Command Full-Stack Launcher (PowerShell)
```powershell
# Connects to PostgreSQL (localhost:5432, user: postgres), runs Go Backend (:8080, auto-migrated & seeded), and React UI (:5173)
.\start-dev.ps1

# Stop running Go (:8080) & React (:5173) dev servers
.\stop-dev.ps1
```

### Option B: Run Backend & Frontend in Separate Terminals
```powershell
# Terminal 1 — Connects to localhost:5432/gobanking and runs Go API on :8080
.\run-backend.ps1

# Terminal 2 — Runs Vite React + TypeScript dev server on :5173
.\run-frontend.ps1
```

### Option C: VS Code / Antigravity IDE Tasks & Debugger
- Press **`Ctrl+Shift+B`** (or `Terminal -> Run Task -> Start Full Stack (DB + Go API + React UI)`) to launch all services.
- Open **Run and Debug (`Ctrl+Shift+D`)** and select **`Debug Go Banking API`** to debug Go code with breakpoints.
- Workspace `.vscode/settings.json` automatically configures `GOROOT`, `GOPATH`, and `PostgreSQL` on integrated terminal `PATH`.

---

## Quick Start (Docker Compose)

1. **Build and launch PostgreSQL, Go API, and React UI**:
   ```bash
   docker compose up --build -d
   ```
   *(Note: Host PostgreSQL port defaults to `5433` so it does not collide with any existing local PostgreSQL instance on `5432`. Override via `POSTGRES_PORT` if desired.)*

2. **Access the running services**:
   - **React Banking Web Portal**: http://localhost:3000
   - **Go REST API Base URL**: http://localhost:8080/api/v1
   - **Interactive Swagger / OpenAPI UI**: http://localhost:8080/swagger/index.html (also proxied at http://localhost:3000/swagger/index.html)
   - **Raw OpenAPI 3.0 JSON Spec**: http://localhost:8080/openapi.json
   - **Health / DB Readiness Probes**: http://localhost:8080/healthz and http://localhost:8080/readyz

3. **Run the containerized Go unit, concurrency, and E2E integration test suite**:
   ```bash
   docker compose --profile test run --rm backend-test
   ```

4. **Stop the stack**:
   ```bash
   docker compose down
   ```

---

## Local Development Setup (Without Full Containerization)

### 1. Start PostgreSQL
Start PostgreSQL via Docker (or point `DATABASE_URL` to a local PostgreSQL 16+ database):
```bash
docker compose up -d postgres
```

### 2. Run the Go Backend
```bash
cd backend
export DATABASE_URL="postgres://postgres:admin@localhost:5432/gobanking?sslmode=disable"
export AUTO_MIGRATE="true"
export AUTO_SEED="true"

# Run all unit, concurrency, and PostgreSQL integration tests
go test -v -count=1 ./...

# Start the Gin API server on :8080
go run ./cmd/api
```
*(In Windows PowerShell, set environment variables with `$env:DATABASE_URL = "..."`, `$env:AUTO_SEED = "true"`.)*

### 3. Run the React + TypeScript Frontend
```bash
cd frontend
npm install

# Run Vitest unit tests & TypeScript typecheck
npm test
npm run typecheck

# Start Vite dev server on http://localhost:5173 (proxies /api and /swagger to :8080)
npm run dev
```

---

## Example API Usage (`curl`)

### 1. Authenticate and obtain a JWT
```bash
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@gobanking.local","password":"Customer@123456"}'
```

### 2. Execute an Idempotent ACID Fund Transfer
```bash
curl -i -X POST http://localhost:8080/api/v1/transactions/transfer \
  -H "Authorization: Bearer <YOUR_JWT_TOKEN>" \
  -H "Idempotency-Key: transfer-demo-0001" \
  -H "Content-Type: application/json" \
  -d '{
    "source_account_id": "<ALICE_CHECKING_UUID>",
    "destination_account_number": "<BOB_CHECKING_BK_NUMBER>",
    "amount_minor": 25000,
    "currency": "USD",
    "description": "Invoice payment"
  }'
```
Re-sending the exact same request with `Idempotency-Key: transfer-demo-0001` safely replays the original transaction receipt with header `X-Idempotent-Replayed: true` and **zero** duplicate ledger mutations.
