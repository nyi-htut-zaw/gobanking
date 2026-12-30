import type {
  Account,
  AccountBalanceSummary,
  AccountStatement,
  AccountStatus,
  AccountType,
  AuditLog,
  AuthResult,
  Customer,
  DailyVolumePoint,
  DashboardSummary,
  KYCStatus,
  LedgerEntry,
  PaginatedResult,
  Role,
  Transaction,
  User,
} from '../types/banking';

const API_BASE = (import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? '';
const TOKEN_STORAGE_KEY = 'gobanking_jwt_token';

export class ApiRequestError extends Error {
  readonly code: string;
  readonly status: number;
  readonly details?: Record<string, unknown>;
  readonly requestId?: string;

  constructor(message: string, status: number, code = 'API_ERROR', details?: Record<string, unknown>, requestId?: string) {
    super(message);
    this.name = 'ApiRequestError';
    this.status = status;
    this.code = code;
    this.details = details;
    this.requestId = requestId;
  }
}

export function getStoredToken(): string | null {
  return localStorage.getItem(TOKEN_STORAGE_KEY);
}

export function setStoredToken(token: string | null): void {
  if (token) {
    localStorage.setItem(TOKEN_STORAGE_KEY, token);
  } else {
    localStorage.removeItem(TOKEN_STORAGE_KEY);
  }
}

interface RequestOptions {
  method?: string;
  body?: unknown;
  idempotencyKey?: string;
  query?: Record<string, string | number | boolean | undefined>;
}

async function requestWithMeta<T>(
  path: string,
  options: RequestOptions = {},
): Promise<{ data: T; replayed: boolean }> {
  const url = new URL(`${API_BASE}${path}`, window.location.origin);
  if (options.query) {
    for (const [k, v] of Object.entries(options.query)) {
      if (v !== undefined && v !== '') {
        url.searchParams.set(k, String(v));
      }
    }
  }

  const headers: Record<string, string> = {
    Accept: 'application/json',
  };
  const token = getStoredToken();
  if (token) {
    headers.Authorization = `Bearer ${token}`;
  }
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  if (options.idempotencyKey) {
    headers['Idempotency-Key'] = options.idempotencyKey;
  }

  const res = await fetch(url.toString(), {
    method: options.method ?? 'GET',
    headers,
    body: options.body !== undefined ? JSON.stringify(options.body) : undefined,
  });

  const payload = await res.json().catch(() => ({}));
  if (!res.ok) {
    const errObj = payload?.error ?? {};
    throw new ApiRequestError(
      errObj.message || `Request failed with status ${res.status}`,
      res.status,
      errObj.code || 'HTTP_ERROR',
      errObj.details,
      errObj.request_id,
    );
  }

  return {
    data: payload.data as T,
    replayed: res.headers.get('X-Idempotent-Replayed') === 'true',
  };
}

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { data } = await requestWithMeta<T>(path, options);
  return data;
}

export const bankingApi = {
  // Auth & Users
  login: (email: string, password: string) =>
    request<AuthResult>('/api/v1/auth/login', { method: 'POST', body: { email, password } }),

  register: (body: {
    email: string;
    password: string;
    first_name: string;
    last_name: string;
    phone: string;
    address?: string;
    date_of_birth?: string;
  }) => request<AuthResult>('/api/v1/auth/register', { method: 'POST', body }),

  getMe: () => request<User>('/api/v1/auth/me'),

  listUsers: (query?: { role?: string; is_active?: string; search?: string; page?: number; page_size?: number }) =>
    request<PaginatedResult<User>>('/api/v1/users', { query }),

  createStaffUser: (body: { email: string; password: string; full_name: string; role: Role }) =>
    request<User>('/api/v1/users', { method: 'POST', body }),

  updateUserStatus: (id: string, is_active: boolean) =>
    request<User>(`/api/v1/users/${id}/status`, { method: 'PATCH', body: { is_active } }),

  // Customers
  listCustomers: (query?: { kyc_status?: string; status?: string; search?: string; page?: number; page_size?: number }) =>
    request<PaginatedResult<Customer>>('/api/v1/customers', { query }),

  createCustomer: (body: {
    first_name: string;
    last_name: string;
    email: string;
    phone: string;
    address?: string;
    date_of_birth?: string;
    kyc_status?: KYCStatus;
  }) => request<Customer>('/api/v1/customers', { method: 'POST', body }),

  updateCustomer: (
    id: string,
    body: {
      first_name: string;
      last_name: string;
      email: string;
      phone: string;
      address: string;
      status: string;
    },
  ) => request<Customer>(`/api/v1/customers/${id}`, { method: 'PUT', body }),

  updateCustomerKYC: (id: string, kyc_status: KYCStatus, notes: string) =>
    request<Customer>(`/api/v1/customers/${id}/kyc`, { method: 'PATCH', body: { kyc_status, notes } }),

  getMyCustomerProfile: () => request<Customer>('/api/v1/customers/me'),

  updateMyCustomerProfile: (body: { phone: string; address: string }) =>
    request<Customer>('/api/v1/customers/me', { method: 'PUT', body }),

  // Accounts
  listAccounts: (query?: {
    customer_id?: string;
    account_type?: string;
    status?: string;
    search?: string;
    page?: number;
    page_size?: number;
  }) => request<PaginatedResult<Account>>('/api/v1/accounts', { query }),

  openAccount: (body: { customer_id?: string; account_type: AccountType; currency: string }) =>
    request<Account>('/api/v1/accounts', { method: 'POST', body }),

  getAccountBalance: (id: string) => request<AccountBalanceSummary>(`/api/v1/accounts/${id}/balance`),

  updateAccountStatus: (id: string, status: AccountStatus, reason: string) =>
    request<Account>(`/api/v1/accounts/${id}/status`, { method: 'PATCH', body: { status, reason } }),

  listAccountLedger: (id: string, query?: { page?: number; page_size?: number; from?: string; to?: string }) =>
    request<PaginatedResult<LedgerEntry>>(`/api/v1/accounts/${id}/ledger`, { query }),

  // Financial Transactions (with Idempotency-Key & replay metadata)
  deposit: (
    idempotencyKey: string,
    body: { account_id?: string; account_number?: string; amount_minor: number; currency: string; description: string },
  ) =>
    requestWithMeta<Transaction>('/api/v1/transactions/deposit', {
      method: 'POST',
      idempotencyKey,
      body,
    }),

  withdraw: (
    idempotencyKey: string,
    body: { account_id?: string; account_number?: string; amount_minor: number; currency: string; description: string },
  ) =>
    requestWithMeta<Transaction>('/api/v1/transactions/withdrawal', {
      method: 'POST',
      idempotencyKey,
      body,
    }),

  transfer: (
    idempotencyKey: string,
    body: {
      source_account_id: string;
      destination_account_number: string;
      amount_minor: number;
      currency: string;
      description: string;
    },
  ) =>
    requestWithMeta<Transaction>('/api/v1/transactions/transfer', {
      method: 'POST',
      idempotencyKey,
      body,
    }),

  listTransactions: (query?: {
    account_id?: string;
    type?: string;
    status?: string;
    search?: string;
    from?: string;
    to?: string;
    page?: number;
    page_size?: number;
  }) => request<PaginatedResult<Transaction>>('/api/v1/transactions', { query }),

  getTransaction: (id: string) => request<Transaction>(`/api/v1/transactions/${id}`),

  // Dashboard & Reports
  getDashboardSummary: (days = 14, currency = 'USD') =>
    request<DashboardSummary>('/api/v1/dashboard/summary', { query: { days, currency } }),

  getDailyVolume: (query: { from?: string; to?: string; currency?: string }) =>
    request<DailyVolumePoint[]>('/api/v1/reports/daily-volume', { query }),

  getAccountStatement: (accountId: string, query?: { from?: string; to?: string }) =>
    request<AccountStatement>(`/api/v1/reports/account-statement/${accountId}`, { query }),

  // Audit Logs (Admin)
  listAuditLogs: (query?: {
    entity_type?: string;
    action?: string;
    actor_user_id?: string;
    page?: number;
    page_size?: number;
  }) => request<PaginatedResult<AuditLog>>('/api/v1/audit-logs', { query }),
};
