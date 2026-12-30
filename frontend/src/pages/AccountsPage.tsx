import React, { useCallback, useEffect, useState } from 'react';
import {
  Add as AddIcon,
  Verified as ReconciledIcon,
} from '@mui/icons-material';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControl,
  Grid,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from '@mui/material';
import { bankingApi } from '../api/client';
import { useAuth } from '../context/AuthContext';
import type {
  Account,
  AccountBalanceSummary,
  AccountStatus,
  AccountType,
  Customer,
  LedgerEntry,
} from '../types/banking';
import { formatMinorToCurrency } from '../utils/money';

export const AccountsPage: React.FC = () => {
  const { isStaff } = useAuth();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<string | null>(null);

  // Open Account modal state
  const [openModal, setOpenModal] = useState(false);
  const [selectedCustomerId, setSelectedCustomerId] = useState('');
  const [accountType, setAccountType] = useState<AccountType>('CHECKING');
  const [currency, setCurrency] = useState('USD');

  // Balance & Ledger Reconciliation inspector modal
  const [selectedAccount, setSelectedAccount] = useState<Account | null>(null);
  const [balanceSummary, setBalanceSummary] = useState<AccountBalanceSummary | null>(null);
  const [ledgerEntries, setLedgerEntries] = useState<LedgerEntry[]>([]);

  const loadAccounts = useCallback(async () => {
    setError(null);
    try {
      const res = await bankingApi.listAccounts({
        search: search || undefined,
        status: statusFilter || undefined,
        page: 1,
        page_size: 50,
      });
      setAccounts(res.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load accounts');
    }
  }, [search, statusFilter]);

  useEffect(() => {
    void loadAccounts();
  }, [loadAccounts]);

  const handleOpenDialog = async () => {
    setOpenModal(true);
    if (isStaff && customers.length === 0) {
      try {
        const res = await bankingApi.listCustomers({ kyc_status: 'VERIFIED', page: 1, page_size: 100 });
        setCustomers(res.items);
        if (res.items.length > 0) {
          setSelectedCustomerId(res.items[0].id);
        }
      } catch {
        // non-fatal
      }
    }
  };

  const handleCreateAccount = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      const created = await bankingApi.openAccount({
        customer_id: isStaff ? selectedCustomerId : undefined,
        account_type: accountType,
        currency,
      });
      setOpenModal(false);
      setFeedback(`Opened ${created.account_type} account ${created.account_number}`);
      await loadAccounts();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to open account');
    }
  };

  const inspectBalanceAndLedger = async (acct: Account) => {
    setSelectedAccount(acct);
    setBalanceSummary(null);
    setLedgerEntries([]);
    try {
      const [bal, ledger] = await Promise.all([
        bankingApi.getAccountBalance(acct.id),
        bankingApi.listAccountLedger(acct.id, { page: 1, page_size: 25 }),
      ]);
      setBalanceSummary(bal);
      setLedgerEntries(ledger.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to inspect balance summary');
    }
  };

  const handleStatusChange = async (acct: Account, nextStatus: AccountStatus) => {
    setError(null);
    try {
      const updated = await bankingApi.updateAccountStatus(acct.id, nextStatus, `Status set to ${nextStatus} via portal`);
      setFeedback(`Account ${updated.account_number} is now ${updated.status}`);
      await loadAccounts();
      if (selectedAccount?.id === acct.id) {
        await inspectBalanceAndLedger(updated);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update account status');
    }
  };

  return (
    <Stack spacing={3}>
      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ sm: 'center' }} spacing={1.5}>
        <Box>
          <Typography variant="h5">Bank Accounts & Balance Reconciliation</Typography>
          <Typography variant="body2" color="text.secondary">
            Manage retail & commercial accounts, inspect minor-unit balances, and verify double-entry ledger proofs
          </Typography>
        </Box>
        <Button variant="contained" startIcon={<AddIcon />} onClick={() => void handleOpenDialog()}>
          Open Bank Account
        </Button>
      </Stack>

      {error && <Alert severity="error" onClose={() => setError(null)}>{error}</Alert>}
      {feedback && <Alert severity="success" onClose={() => setFeedback(null)}>{feedback}</Alert>}

      <Card>
        <CardContent>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ mb: 2.5 }}>
            <TextField
              size="small"
              label="Search Account # or Customer"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              sx={{ minWidth: 260 }}
            />
            <FormControl size="small" sx={{ minWidth: 180 }}>
              <InputLabel>Status</InputLabel>
              <Select label="Status" value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
                <MenuItem value="">All Statuses</MenuItem>
                <MenuItem value="ACTIVE">ACTIVE</MenuItem>
                <MenuItem value="FROZEN">FROZEN</MenuItem>
                <MenuItem value="CLOSED">CLOSED</MenuItem>
              </Select>
            </FormControl>
          </Stack>

          <Box sx={{ overflowX: 'auto' }}>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>Account Number</TableCell>
                  <TableCell>Owner</TableCell>
                  <TableCell>Type</TableCell>
                  <TableCell>Status</TableCell>
                  <TableCell align="right">Balance</TableCell>
                  <TableCell align="right">Minor Units</TableCell>
                  <TableCell align="right">Actions</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {accounts.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={7} align="center" sx={{ py: 4 }}>
                      No bank accounts found.
                    </TableCell>
                  </TableRow>
                ) : (
                  accounts.map((acct) => (
                    <TableRow key={acct.id} hover>
                      <TableCell sx={{ fontFamily: 'monospace', fontWeight: 600 }}>{acct.account_number}</TableCell>
                      <TableCell>
                        <Typography variant="body2" fontWeight={500}>
                          {acct.customer_name || 'Self'}
                        </Typography>
                        <Typography variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace' }}>
                          {acct.customer_number}
                        </Typography>
                      </TableCell>
                      <TableCell>{acct.account_type}</TableCell>
                      <TableCell>
                        <Chip
                          size="small"
                          label={acct.status}
                          color={acct.status === 'ACTIVE' ? 'success' : acct.status === 'FROZEN' ? 'warning' : 'default'}
                        />
                      </TableCell>
                      <TableCell align="right" sx={{ fontWeight: 700, fontVariantNumeric: 'tabular-nums' }}>
                        {formatMinorToCurrency(acct.balance_minor, acct.currency)}
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace', color: 'text.secondary' }}>
                        {acct.balance_minor.toLocaleString()}
                      </TableCell>
                      <TableCell align="right">
                        <Stack direction="row" spacing={1} justifyContent="flex-end">
                          <Button size="small" variant="outlined" onClick={() => void inspectBalanceAndLedger(acct)}>
                            Reconcile & Ledger
                          </Button>
                          {isStaff && acct.status === 'ACTIVE' && (
                            <Button size="small" color="warning" onClick={() => void handleStatusChange(acct, 'FROZEN')}>
                              Freeze
                            </Button>
                          )}
                          {isStaff && acct.status === 'FROZEN' && (
                            <Button size="small" color="success" onClick={() => void handleStatusChange(acct, 'ACTIVE')}>
                              Activate
                            </Button>
                          )}
                          {isStaff && acct.status !== 'CLOSED' && acct.balance_minor === 0 && (
                            <Button size="small" color="error" onClick={() => void handleStatusChange(acct, 'CLOSED')}>
                              Close
                            </Button>
                          )}
                        </Stack>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </Box>
        </CardContent>
      </Card>

      {/* Open New Bank Account Dialog */}
      <Dialog open={openModal} onClose={() => setOpenModal(false)} maxWidth="xs" fullWidth>
        <DialogTitle>Open New Bank Account</DialogTitle>
        <Box component="form" onSubmit={handleCreateAccount}>
          <DialogContent>
            <Stack spacing={2.2} sx={{ mt: 0.5 }}>
              {isStaff && (
                <FormControl fullWidth required>
                  <InputLabel>Verified Customer</InputLabel>
                  <Select
                    label="Verified Customer"
                    value={selectedCustomerId}
                    onChange={(e) => setSelectedCustomerId(e.target.value)}
                  >
                    {customers.map((c) => (
                      <MenuItem key={c.id} value={c.id}>
                        {c.first_name} {c.last_name} ({c.customer_number})
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
              )}
              <FormControl fullWidth>
                <InputLabel>Account Type</InputLabel>
                <Select
                  label="Account Type"
                  value={accountType}
                  onChange={(e) => setAccountType(e.target.value as AccountType)}
                >
                  <MenuItem value="CHECKING">CHECKING</MenuItem>
                  <MenuItem value="SAVINGS">SAVINGS</MenuItem>
                  <MenuItem value="BUSINESS">BUSINESS</MenuItem>
                </Select>
              </FormControl>
              <FormControl fullWidth>
                <InputLabel>ISO-4217 Currency</InputLabel>
                <Select label="ISO-4217 Currency" value={currency} onChange={(e) => setCurrency(e.target.value)}>
                  <MenuItem value="USD">USD — US Dollar</MenuItem>
                  <MenuItem value="EUR">EUR — Euro</MenuItem>
                  <MenuItem value="GBP">GBP — British Pound</MenuItem>
                </Select>
              </FormControl>
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setOpenModal(false)}>Cancel</Button>
            <Button type="submit" variant="contained">
              Open Account
            </Button>
          </DialogActions>
        </Box>
      </Dialog>

      {/* Balance Reconciliation & Immutable Ledger Proof Dialog */}
      <Dialog open={Boolean(selectedAccount)} onClose={() => setSelectedAccount(null)} maxWidth="md" fullWidth>
        <DialogTitle>
          Account Balance & Double-Entry Ledger Proof — {selectedAccount?.account_number}
        </DialogTitle>
        <DialogContent dividers>
          {balanceSummary && (
            <Stack spacing={2.5}>
              <Grid container spacing={2}>
                <Grid item xs={12} sm={4}>
                  <Card variant="outlined">
                    <CardContent>
                      <Typography variant="caption" color="text.secondary">
                        Current Stored Balance
                      </Typography>
                      <Typography variant="h6" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                        {formatMinorToCurrency(balanceSummary.balance_minor, balanceSummary.currency)}
                      </Typography>
                      <Typography variant="caption" sx={{ fontFamily: 'monospace' }}>
                        {balanceSummary.balance_minor} minor units
                      </Typography>
                    </CardContent>
                  </Card>
                </Grid>
                <Grid item xs={12} sm={4}>
                  <Card variant="outlined">
                    <CardContent>
                      <Typography variant="caption" color="text.secondary">
                        Credits − Debits (Ledger Sum)
                      </Typography>
                      <Typography variant="h6" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                        {formatMinorToCurrency(balanceSummary.net_ledger_balance_minor, balanceSummary.currency)}
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        +{formatMinorToCurrency(balanceSummary.total_credits_minor, balanceSummary.currency)} / −
                        {formatMinorToCurrency(balanceSummary.total_debits_minor, balanceSummary.currency)}
                      </Typography>
                    </CardContent>
                  </Card>
                </Grid>
                <Grid item xs={12} sm={4}>
                  <Card variant="outlined">
                    <CardContent>
                      <Typography variant="caption" color="text.secondary">
                        Reconciliation Integrity
                      </Typography>
                      <Stack direction="row" spacing={1} alignItems="center" sx={{ mt: 0.5 }}>
                        <Chip
                          icon={<ReconciledIcon />}
                          label={balanceSummary.is_reconciled ? 'RECONCILED' : 'DRIFT DETECTED'}
                          color={balanceSummary.is_reconciled ? 'success' : 'error'}
                          size="small"
                        />
                      </Stack>
                      <Typography variant="caption" color="text.secondary">
                        {balanceSummary.ledger_entry_count} immutable ledger entries
                      </Typography>
                    </CardContent>
                  </Card>
                </Grid>
              </Grid>

              <Divider />

              <Typography variant="subtitle1">Immutable Ledger Entries (Before & After Proofs)</Typography>
              <Box sx={{ overflowX: 'auto' }}>
                <Table size="small">
                  <TableHead>
                    <TableRow>
                      <TableCell>Reference</TableCell>
                      <TableCell>Direction</TableCell>
                      <TableCell align="right">Before</TableCell>
                      <TableCell align="right">Change</TableCell>
                      <TableCell align="right">After</TableCell>
                      <TableCell>Timestamp</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {ledgerEntries.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={6} align="center">
                          No ledger entries yet (zero balance).
                        </TableCell>
                      </TableRow>
                    ) : (
                      ledgerEntries.map((le) => (
                        <TableRow key={le.id}>
                          <TableCell sx={{ fontFamily: 'monospace', fontSize: '0.8rem' }}>{le.reference_number}</TableCell>
                          <TableCell>
                            <Chip
                              size="small"
                              label={le.entry_type}
                              color={le.entry_type === 'CREDIT' ? 'success' : 'error'}
                              variant="outlined"
                            />
                          </TableCell>
                          <TableCell align="right" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                            {formatMinorToCurrency(le.balance_before_minor, le.currency)}
                          </TableCell>
                          <TableCell
                            align="right"
                            sx={{
                              fontWeight: 700,
                              fontVariantNumeric: 'tabular-nums',
                              color: le.entry_type === 'CREDIT' ? 'success.main' : 'error.main',
                            }}
                          >
                            {le.entry_type === 'CREDIT' ? '+' : '−'}
                            {formatMinorToCurrency(le.amount_minor, le.currency)}
                          </TableCell>
                          <TableCell align="right" sx={{ fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>
                            {formatMinorToCurrency(le.balance_after_minor, le.currency)}
                          </TableCell>
                          <TableCell>{new Date(le.created_at).toLocaleString()}</TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </Box>
            </Stack>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setSelectedAccount(null)}>Close</Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
};
