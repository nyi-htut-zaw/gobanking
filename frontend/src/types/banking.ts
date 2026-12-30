export type Role = 'ADMIN' | 'TELLER' | 'CUSTOMER';
export type KYCStatus = 'PENDING' | 'VERIFIED' | 'REJECTED';
export type CustomerStatus = 'ACTIVE' | 'SUSPENDED' | 'CLOSED';
export type AccountType = 'CHECKING' | 'SAVINGS' | 'BUSINESS';
export type AccountStatus = 'ACTIVE' | 'FROZEN' | 'CLOSED';
export type TransactionType = 'DEPOSIT' | 'WITHDRAWAL' | 'TRANSFER';
export type TransactionStatus = 'COMPLETED' | 'FAILED' | 'REVERSED';
export type LedgerEntryType = 'DEBIT' | 'CREDIT';

export interface User {
  id: string;
  email: string;
  full_name: string;
  role: Role;
  is_active: boolean;
  customer_id?: string;
  last_login_at?: string;
  created_at: string;
  updated_at: string;
}

export interface AuthResult {
  access_token: string;
  token_type: string;
  expires_at: string;
  user: User;
}

export interface Customer {
  id: string;
  user_id?: string;
  customer_number: string;
  first_name: string;
  last_name: string;
  email: string;
  phone: string;
  date_of_birth?: string;
  address: string;
  kyc_status: KYCStatus;
  status: CustomerStatus;
  created_by?: string;
  created_at: string;
  updated_at: string;
}

export interface Account {
  id: string;
  customer_id: string;
  customer_name?: string;
  customer_number?: string;
  account_number: string;
  account_type: AccountType;
  currency: string;
  balance_minor: number;
  balance_formatted: string;
  status: AccountStatus;
  version: number;
  opened_by?: string;
  created_at: string;
  updated_at: string;
  closed_at?: string;
}

export interface AccountBalanceSummary {
  account_id: string;
  account_number: string;
  account_type: AccountType;
  status: AccountStatus;
  currency: string;
  balance_minor: number;
  balance_formatted: string;
  total_credits_minor: number;
  total_credits_formatted: string;
  total_debits_minor: number;
  total_debits_formatted: string;
  net_ledger_balance_minor: number;
  ledger_entry_count: number;
  is_reconciled: boolean;
  as_of: string;
}

export interface LedgerEntry {
  id: string;
  transaction_id: string;
  reference_number?: string;
  transaction_type?: TransactionType;
  description?: string;
  account_id: string;
  account_number?: string;
  entry_type: LedgerEntryType;
  amount_minor: number;
  amount_formatted: string;
  currency: string;
  balance_before_minor: number;
  balance_before_formatted: string;
  balance_after_minor: number;
  balance_after_formatted: string;
  created_at: string;
}

export interface Transaction {
  id: string;
  reference_number: string;
  idempotency_key: string;
  type: TransactionType;
  status: TransactionStatus;
  source_account_id?: string;
  source_account_number?: string;
  destination_account_id?: string;
  destination_account_number?: string;
  amount_minor: number;
  amount_formatted: string;
  currency: string;
  description: string;
  initiated_by: string;
  ledger_entries?: LedgerEntry[];
  created_at: string;
}

export interface DailyVolumePoint {
  date: string;
  currency: string;
  deposits_minor: number;
  deposits_formatted: string;
  withdrawals_minor: number;
  withdrawals_formatted: string;
  transfers_minor: number;
  transfers_formatted: string;
  tx_count: number;
}

export interface DashboardSummary {
  scope: 'BANK_WIDE' | 'CUSTOMER';
  currency: string;
  total_customers: number;
  verified_customers: number;
  total_accounts: number;
  active_accounts: number;
  frozen_accounts: number;
  total_balance_minor: number;
  total_balance_formatted: string;
  total_deposits_volume_minor: number;
  total_deposits_volume_formatted: string;
  total_withdrawals_volume_minor: number;
  total_withdrawals_volume_formatted: string;
  total_transfers_volume_minor: number;
  total_transfers_volume_formatted: string;
  transaction_count_window: number;
  window_days: number;
  daily_volume: DailyVolumePoint[];
  recent_transactions: Transaction[];
}

export interface AccountStatement {
  account: Account;
  period_start: string;
  period_end: string;
  opening_balance_minor: number;
  opening_balance_formatted: string;
  closing_balance_minor: number;
  closing_balance_formatted: string;
  total_credits_minor: number;
  total_credits_formatted: string;
  total_debits_minor: number;
  total_debits_formatted: string;
  entry_count: number;
  entries: LedgerEntry[];
  generated_at: string;
}

export interface AuditLog {
  id: string;
  actor_user_id?: string;
  actor_role?: Role;
  action: string;
  entity_type: string;
  entity_id?: string;
  old_values?: Record<string, unknown>;
  new_values?: Record<string, unknown>;
  ip_address: string;
  user_agent: string;
  request_id: string;
  created_at: string;
}

export interface PaginatedResult<T> {
  items: T[];
  total_count: number;
  page: number;
  page_size: number;
  total_pages: number;
}
