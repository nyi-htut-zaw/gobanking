package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gobanking/backend/internal/database"
	"github.com/gobanking/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ReportRepository executes read-optimized analytical queries for dashboards and statements.
type ReportRepository interface {
	GetBankSummaryKPIs(ctx context.Context, currency string, since time.Time) (*domain.DashboardSummary, error)
	GetCustomerSummaryKPIs(ctx context.Context, customerID uuid.UUID, currency string, since time.Time) (*domain.DashboardSummary, error)
	GetDailyVolume(ctx context.Context, customerID *uuid.UUID, currency string, startDate, endDate time.Time) ([]domain.DailyVolumePoint, error)
	GetAccountStatementEntries(ctx context.Context, account *domain.Account, from, to time.Time) (*domain.AccountStatement, error)
}

// PgReportRepository implements ReportRepository over pgx and TxManager.
type PgReportRepository struct {
	txMgr database.TxManager
}

// NewReportRepository constructs a PgReportRepository.
func NewReportRepository(txMgr database.TxManager) *PgReportRepository {
	return &PgReportRepository{txMgr: txMgr}
}

// GetBankSummaryKPIs aggregates bank-wide customer, account, balance, and transaction metrics.
func (r *PgReportRepository) GetBankSummaryKPIs(ctx context.Context, currency string, since time.Time) (*domain.DashboardSummary, error) {
	conn := r.txMgr.Conn(ctx)
	summary := &domain.DashboardSummary{
		Scope:    "BANK_WIDE",
		Currency: currency,
	}

	if err := conn.QueryRow(ctx, `
		SELECT
			COUNT(*)::BIGINT,
			COALESCE(SUM(CASE WHEN kyc_status = 'VERIFIED' THEN 1 ELSE 0 END), 0)::BIGINT
		FROM customers
	`).Scan(&summary.TotalCustomers, &summary.VerifiedCustomers); err != nil {
		return nil, fmt.Errorf("aggregate bank customers: %w", err)
	}

	if err := conn.QueryRow(ctx, `
		SELECT
			COUNT(*)::BIGINT,
			COALESCE(SUM(CASE WHEN status = 'ACTIVE' THEN 1 ELSE 0 END), 0)::BIGINT,
			COALESCE(SUM(CASE WHEN status = 'FROZEN' THEN 1 ELSE 0 END), 0)::BIGINT,
			COALESCE(SUM(CASE WHEN status <> 'CLOSED' THEN balance_minor ELSE 0 END), 0)::BIGINT
		FROM accounts
		WHERE currency = $1
	`, currency).Scan(
		&summary.TotalAccounts,
		&summary.ActiveAccounts,
		&summary.FrozenAccounts,
		&summary.TotalBalanceMinor,
	); err != nil {
		return nil, fmt.Errorf("aggregate bank accounts: %w", err)
	}

	if err := conn.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN type = 'DEPOSIT'    THEN amount_minor ELSE 0 END), 0)::BIGINT,
			COALESCE(SUM(CASE WHEN type = 'WITHDRAWAL' THEN amount_minor ELSE 0 END), 0)::BIGINT,
			COALESCE(SUM(CASE WHEN type = 'TRANSFER'   THEN amount_minor ELSE 0 END), 0)::BIGINT,
			COUNT(*)::BIGINT
		FROM transactions
		WHERE currency = $1
		  AND status = 'COMPLETED'
		  AND created_at >= $2
	`, currency, since).Scan(
		&summary.TotalDepositsVolumeMinor,
		&summary.TotalWithdrawalsVolumeMinor,
		&summary.TotalTransfersVolumeMinor,
		&summary.TransactionCountWindow,
	); err != nil {
		return nil, fmt.Errorf("aggregate bank transactions: %w", err)
	}

	summary.PopulateFormatted()
	return summary, nil
}

// GetCustomerSummaryKPIs aggregates personal account balances and transaction volumes for a single customer.
func (r *PgReportRepository) GetCustomerSummaryKPIs(
	ctx context.Context,
	customerID uuid.UUID,
	currency string,
	since time.Time,
) (*domain.DashboardSummary, error) {
	conn := r.txMgr.Conn(ctx)
	summary := &domain.DashboardSummary{
		Scope:          "CUSTOMER",
		Currency:       currency,
		TotalCustomers: 1,
	}

	var kycStr string
	if err := conn.QueryRow(ctx, `SELECT kyc_status FROM customers WHERE id = $1`, customerID).Scan(&kycStr); err == nil {
		if domain.KYCStatus(kycStr) == domain.KYCVerified {
			summary.VerifiedCustomers = 1
		}
	}

	if err := conn.QueryRow(ctx, `
		SELECT
			COUNT(*)::BIGINT,
			COALESCE(SUM(CASE WHEN status = 'ACTIVE' THEN 1 ELSE 0 END), 0)::BIGINT,
			COALESCE(SUM(CASE WHEN status = 'FROZEN' THEN 1 ELSE 0 END), 0)::BIGINT,
			COALESCE(SUM(CASE WHEN status <> 'CLOSED' THEN balance_minor ELSE 0 END), 0)::BIGINT
		FROM accounts
		WHERE customer_id = $1 AND currency = $2
	`, customerID, currency).Scan(
		&summary.TotalAccounts,
		&summary.ActiveAccounts,
		&summary.FrozenAccounts,
		&summary.TotalBalanceMinor,
	); err != nil {
		return nil, fmt.Errorf("aggregate customer accounts: %w", err)
	}

	if err := conn.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN t.type = 'DEPOSIT'    THEN t.amount_minor ELSE 0 END), 0)::BIGINT,
			COALESCE(SUM(CASE WHEN t.type = 'WITHDRAWAL' THEN t.amount_minor ELSE 0 END), 0)::BIGINT,
			COALESCE(SUM(CASE WHEN t.type = 'TRANSFER'   THEN t.amount_minor ELSE 0 END), 0)::BIGINT,
			COUNT(*)::BIGINT
		FROM transactions t
		LEFT JOIN accounts sa ON sa.id = t.source_account_id
		LEFT JOIN accounts da ON da.id = t.destination_account_id
		WHERE (sa.customer_id = $1 OR da.customer_id = $1)
		  AND t.currency = $2
		  AND t.status = 'COMPLETED'
		  AND t.created_at >= $3
	`, customerID, currency, since).Scan(
		&summary.TotalDepositsVolumeMinor,
		&summary.TotalWithdrawalsVolumeMinor,
		&summary.TotalTransfersVolumeMinor,
		&summary.TransactionCountWindow,
	); err != nil {
		return nil, fmt.Errorf("aggregate customer transactions: %w", err)
	}

	summary.PopulateFormatted()
	return summary, nil
}

// GetDailyVolume returns a contiguous gap-free daily time series of completed deposits, withdrawals, and transfers.
func (r *PgReportRepository) GetDailyVolume(
	ctx context.Context,
	customerID *uuid.UUID,
	currency string,
	startDate, endDate time.Time,
) ([]domain.DailyVolumePoint, error) {
	conn := r.txMgr.Conn(ctx)
	startStr := startDate.UTC().Format("2006-01-02")
	endStr := endDate.UTC().Format("2006-01-02")

	var rows pgx.Rows
	var err error
	if customerID == nil {
		rows, err = conn.Query(ctx, `
			WITH days AS (
				SELECT generate_series($1::date, $2::date, INTERVAL '1 day')::date AS day
			),
			agg AS (
				SELECT
					(created_at AT TIME ZONE 'UTC')::date AS day,
					COALESCE(SUM(CASE WHEN type = 'DEPOSIT'    THEN amount_minor ELSE 0 END), 0)::BIGINT AS deposits_minor,
					COALESCE(SUM(CASE WHEN type = 'WITHDRAWAL' THEN amount_minor ELSE 0 END), 0)::BIGINT AS withdrawals_minor,
					COALESCE(SUM(CASE WHEN type = 'TRANSFER'   THEN amount_minor ELSE 0 END), 0)::BIGINT AS transfers_minor,
					COUNT(*)::BIGINT AS tx_count
				FROM transactions
				WHERE currency = $3
				  AND status = 'COMPLETED'
				  AND (created_at AT TIME ZONE 'UTC')::date BETWEEN $1::date AND $2::date
				GROUP BY 1
			)
			SELECT
				TO_CHAR(d.day, 'YYYY-MM-DD') AS date_str,
				COALESCE(a.deposits_minor, 0)::BIGINT,
				COALESCE(a.withdrawals_minor, 0)::BIGINT,
				COALESCE(a.transfers_minor, 0)::BIGINT,
				COALESCE(a.tx_count, 0)::BIGINT
			FROM days d
			LEFT JOIN agg a ON a.day = d.day
			ORDER BY d.day ASC
		`, startStr, endStr, currency)
	} else {
		rows, err = conn.Query(ctx, `
			WITH days AS (
				SELECT generate_series($1::date, $2::date, INTERVAL '1 day')::date AS day
			),
			agg AS (
				SELECT
					(t.created_at AT TIME ZONE 'UTC')::date AS day,
					COALESCE(SUM(CASE WHEN t.type = 'DEPOSIT'    THEN t.amount_minor ELSE 0 END), 0)::BIGINT AS deposits_minor,
					COALESCE(SUM(CASE WHEN t.type = 'WITHDRAWAL' THEN t.amount_minor ELSE 0 END), 0)::BIGINT AS withdrawals_minor,
					COALESCE(SUM(CASE WHEN t.type = 'TRANSFER'   THEN t.amount_minor ELSE 0 END), 0)::BIGINT AS transfers_minor,
					COUNT(*)::BIGINT AS tx_count
				FROM transactions t
				LEFT JOIN accounts sa ON sa.id = t.source_account_id
				LEFT JOIN accounts da ON da.id = t.destination_account_id
				WHERE (sa.customer_id = $4 OR da.customer_id = $4)
				  AND t.currency = $3
				  AND t.status = 'COMPLETED'
				  AND (t.created_at AT TIME ZONE 'UTC')::date BETWEEN $1::date AND $2::date
				GROUP BY 1
			)
			SELECT
				TO_CHAR(d.day, 'YYYY-MM-DD') AS date_str,
				COALESCE(a.deposits_minor, 0)::BIGINT,
				COALESCE(a.withdrawals_minor, 0)::BIGINT,
				COALESCE(a.transfers_minor, 0)::BIGINT,
				COALESCE(a.tx_count, 0)::BIGINT
			FROM days d
			LEFT JOIN agg a ON a.day = d.day
			ORDER BY d.day ASC
		`, startStr, endStr, currency, *customerID)
	}
	if err != nil {
		return nil, fmt.Errorf("query daily volume: %w", err)
	}
	defer rows.Close()

	points := make([]domain.DailyVolumePoint, 0)
	for rows.Next() {
		p := domain.DailyVolumePoint{Currency: currency}
		if err := rows.Scan(
			&p.Date,
			&p.DepositsMinor,
			&p.WithdrawalsMinor,
			&p.TransfersMinor,
			&p.TxCount,
		); err != nil {
			return nil, fmt.Errorf("scan daily volume row: %w", err)
		}
		p.PopulateFormatted()
		points = append(points, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate daily volume rows: %w", err)
	}
	return points, nil
}

// GetAccountStatementEntries builds an opening/closing balance statement from immutable ledger_entries.
func (r *PgReportRepository) GetAccountStatementEntries(
	ctx context.Context,
	account *domain.Account,
	from, to time.Time,
) (*domain.AccountStatement, error) {
	conn := r.txMgr.Conn(ctx)

	rows, err := conn.Query(ctx, `
		SELECT
			le.id, le.transaction_id, t.reference_number, t.type, t.description,
			le.account_id, a.account_number, a.customer_id, le.entry_type,
			le.amount_minor, le.currency, le.balance_before_minor, le.balance_after_minor, le.created_at
		FROM ledger_entries le
		JOIN accounts a ON a.id = le.account_id
		JOIN transactions t ON t.id = le.transaction_id
		WHERE le.account_id = $1
		  AND le.created_at >= $2
		  AND le.created_at <= $3
		ORDER BY le.created_at ASC, le.id ASC
	`, account.ID, from, to)
	if err != nil {
		return nil, fmt.Errorf("query statement ledger entries: %w", err)
	}
	defer rows.Close()

	entries := make([]domain.LedgerEntry, 0)
	var creditsMinor, debitsMinor int64
	for rows.Next() {
		le, err := scanLedgerRow(rows)
		if err != nil {
			return nil, err
		}
		if le.EntryType == domain.LedgerEntryCredit {
			creditsMinor += le.AmountMinor
		} else {
			debitsMinor += le.AmountMinor
		}
		entries = append(entries, *le)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate statement entries: %w", err)
	}

	var openingMinor, closingMinor int64
	if len(entries) > 0 {
		openingMinor = entries[0].BalanceBeforeMinor
		closingMinor = entries[len(entries)-1].BalanceAfterMinor
	} else {
		// Derive balance immediately preceding `from` when no activity occurred inside [from, to].
		err := conn.QueryRow(ctx, `
			SELECT balance_after_minor
			FROM ledger_entries
			WHERE account_id = $1 AND created_at < $2
			ORDER BY created_at DESC, id DESC
			LIMIT 1
		`, account.ID, from).Scan(&openingMinor)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("lookup prior balance for statement: %w", err)
		}
		closingMinor = openingMinor
	}

	stmt := &domain.AccountStatement{
		Account:             *account,
		PeriodStart:         from.UTC(),
		PeriodEnd:           to.UTC(),
		OpeningBalanceMinor: openingMinor,
		ClosingBalanceMinor: closingMinor,
		TotalCreditsMinor:   creditsMinor,
		TotalDebitsMinor:    debitsMinor,
		EntryCount:          int64(len(entries)),
		Entries:             entries,
		GeneratedAt:         time.Now().UTC(),
	}
	stmt.PopulateFormatted()
	return stmt, nil
}
