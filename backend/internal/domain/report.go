package domain

import (
	"time"

	"github.com/gobanking/backend/internal/money"
)

// DailyVolumePoint represents aggregated completed transaction volume for a single calendar date.
type DailyVolumePoint struct {
	Date                 string `json:"date"`
	Currency             string `json:"currency"`
	DepositsMinor        int64  `json:"deposits_minor"`
	DepositsFormatted    string `json:"deposits_formatted"`
	WithdrawalsMinor     int64  `json:"withdrawals_minor"`
	WithdrawalsFormatted string `json:"withdrawals_formatted"`
	TransfersMinor       int64  `json:"transfers_minor"`
	TransfersFormatted   string `json:"transfers_formatted"`
	TxCount              int64  `json:"tx_count"`
}

// PopulateFormatted computes fixed-point strings for all minor-unit fields.
func (p *DailyVolumePoint) PopulateFormatted() {
	p.DepositsFormatted = money.FormatMinor(p.DepositsMinor, p.Currency)
	p.WithdrawalsFormatted = money.FormatMinor(p.WithdrawalsMinor, p.Currency)
	p.TransfersFormatted = money.FormatMinor(p.TransfersMinor, p.Currency)
}

// DashboardSummary bundles role-scoped KPIs, daily volume trends, and recent activity.
type DashboardSummary struct {
	Scope                           string             `json:"scope"`
	Currency                        string             `json:"currency"`
	TotalCustomers                  int64              `json:"total_customers"`
	VerifiedCustomers               int64              `json:"verified_customers"`
	TotalAccounts                   int64              `json:"total_accounts"`
	ActiveAccounts                  int64              `json:"active_accounts"`
	FrozenAccounts                  int64              `json:"frozen_accounts"`
	TotalBalanceMinor               int64              `json:"total_balance_minor"`
	TotalBalanceFormatted           string             `json:"total_balance_formatted"`
	TotalDepositsVolumeMinor        int64              `json:"total_deposits_volume_minor"`
	TotalDepositsVolumeFormatted    string             `json:"total_deposits_volume_formatted"`
	TotalWithdrawalsVolumeMinor     int64              `json:"total_withdrawals_volume_minor"`
	TotalWithdrawalsVolumeFormatted string             `json:"total_withdrawals_volume_formatted"`
	TotalTransfersVolumeMinor       int64              `json:"total_transfers_volume_minor"`
	TotalTransfersVolumeFormatted   string             `json:"total_transfers_volume_formatted"`
	TransactionCountWindow          int64              `json:"transaction_count_window"`
	WindowDays                      int                `json:"window_days"`
	DailyVolume                     []DailyVolumePoint `json:"daily_volume"`
	RecentTransactions              []Transaction      `json:"recent_transactions"`
}

// PopulateFormatted formats all minor-unit totals and nested chart/transaction collections.
func (d *DashboardSummary) PopulateFormatted() {
	d.TotalBalanceFormatted = money.FormatMinor(d.TotalBalanceMinor, d.Currency)
	d.TotalDepositsVolumeFormatted = money.FormatMinor(d.TotalDepositsVolumeMinor, d.Currency)
	d.TotalWithdrawalsVolumeFormatted = money.FormatMinor(d.TotalWithdrawalsVolumeMinor, d.Currency)
	d.TotalTransfersVolumeFormatted = money.FormatMinor(d.TotalTransfersVolumeMinor, d.Currency)
	if d.DailyVolume == nil {
		d.DailyVolume = make([]DailyVolumePoint, 0)
	}
	for i := range d.DailyVolume {
		d.DailyVolume[i].PopulateFormatted()
	}
	if d.RecentTransactions == nil {
		d.RecentTransactions = make([]Transaction, 0)
	}
	for i := range d.RecentTransactions {
		d.RecentTransactions[i].PopulateFormatted()
	}
}

// AccountStatement represents an itemized financial statement over a specified date window.
type AccountStatement struct {
	Account                 Account       `json:"account"`
	PeriodStart             time.Time     `json:"period_start"`
	PeriodEnd               time.Time     `json:"period_end"`
	OpeningBalanceMinor     int64         `json:"opening_balance_minor"`
	OpeningBalanceFormatted string        `json:"opening_balance_formatted"`
	ClosingBalanceMinor     int64         `json:"closing_balance_minor"`
	ClosingBalanceFormatted string        `json:"closing_balance_formatted"`
	TotalCreditsMinor       int64         `json:"total_credits_minor"`
	TotalCreditsFormatted   string        `json:"total_credits_formatted"`
	TotalDebitsMinor        int64         `json:"total_debits_minor"`
	TotalDebitsFormatted    string        `json:"total_debits_formatted"`
	EntryCount              int64         `json:"entry_count"`
	Entries                 []LedgerEntry `json:"entries"`
	GeneratedAt             time.Time     `json:"generated_at"`
}

// PopulateFormatted formats all minor-unit totals on AccountStatement.
func (s *AccountStatement) PopulateFormatted() {
	cur := s.Account.Currency
	s.Account.PopulateFormatted()
	s.OpeningBalanceFormatted = money.FormatMinor(s.OpeningBalanceMinor, cur)
	s.ClosingBalanceFormatted = money.FormatMinor(s.ClosingBalanceMinor, cur)
	s.TotalCreditsFormatted = money.FormatMinor(s.TotalCreditsMinor, cur)
	s.TotalDebitsFormatted = money.FormatMinor(s.TotalDebitsMinor, cur)
	if s.Entries == nil {
		s.Entries = make([]LedgerEntry, 0)
	}
	for i := range s.Entries {
		s.Entries[i].PopulateFormatted()
	}
}
