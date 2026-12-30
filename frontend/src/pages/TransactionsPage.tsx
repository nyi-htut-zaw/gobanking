import React, { useCallback, useEffect, useState } from 'react';
import { Autorenew as RotateKeyIcon } from '@mui/icons-material';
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
  FormControl,
  Grid,
  IconButton,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import { bankingApi } from '../api/client';
import type { Account, Transaction, TransactionType } from '../types/banking';
import {
  formatMinorToCurrency,
  generateIdempotencyKey,
  parsePositiveTransactionMinor,
} from '../utils/money';

export const TransactionsPage: React.FC = () => {
  const [tab, setTab] = useState<TransactionType>('TRANSFER');
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [transactions, setTransactions] = useState<Transaction[]>([]);
  const [totalCount, setTotalCount] = useState(0);

  // Transaction execution form state
  const [sourceAccountId, setSourceAccountId] = useState('');
  const [destAccountNumber, setDestAccountNumber] = useState('');
  const [amountInput, setAmountInput] = useState('');
  const [description, setDescription] = useState('');
  const [idempotencyKey, setIdempotencyKey] = useState(() => generateIdempotencyKey());
  const [submitting, setSubmitting] = useState(false);

  // History filters
  const [typeFilter, setTypeFilter] = useState('');
  const [searchFilter, setSearchFilter] = useState('');
  const [receipt, setReceipt] = useState<Transaction | null>(null);

  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ message: string; replayed: boolean } | null>(null);

  const loadData = useCallback(async () => {
    try {
      const [acctRes, txRes] = await Promise.all([
        bankingApi.listAccounts({ status: 'ACTIVE', page: 1, page_size: 100 }),
        bankingApi.listTransactions({
          type: typeFilter || undefined,
          search: searchFilter || undefined,
          page: 1,
          page_size: 30,
        }),
      ]);
      setAccounts(acctRes.items);
      setTransactions(txRes.items);
      setTotalCount(txRes.total_count);
      if (acctRes.items.length > 0 && !sourceAccountId) {
        setSourceAccountId(acctRes.items[0].id);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load accounts and transactions');
    }
  }, [typeFilter, searchFilter, sourceAccountId]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const selectedAccount = accounts.find((a) => a.id === sourceAccountId);

  const rotateKey = () => {
    setIdempotencyKey(generateIdempotencyKey());
  };

  const handleSubmitTransaction = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setFeedback(null);

    if (!selectedAccount) {
      setError('Please select an active bank account');
      return;
    }

    let amountMinor: number;
    try {
      amountMinor = parsePositiveTransactionMinor(amountInput, selectedAccount.currency);
    } catch (parseErr) {
      setError(parseErr instanceof Error ? parseErr.message : 'Invalid amount');
      return;
    }

    setSubmitting(true);
    try {
      let res: { data: Transaction; replayed: boolean };
      if (tab === 'DEPOSIT') {
        res = await bankingApi.deposit(idempotencyKey, {
          account_id: selectedAccount.id,
          amount_minor: amountMinor,
          currency: selectedAccount.currency,
          description: description || 'Portal deposit',
        });
      } else if (tab === 'WITHDRAWAL') {
        res = await bankingApi.withdraw(idempotencyKey, {
          account_id: selectedAccount.id,
          amount_minor: amountMinor,
          currency: selectedAccount.currency,
          description: description || 'Portal withdrawal',
        });
      } else {
        if (!destAccountNumber.trim()) {
          throw new Error('Destination account number (e.g. BK-...) is required');
        }
        res = await bankingApi.transfer(idempotencyKey, {
          source_account_id: selectedAccount.id,
          destination_account_number: destAccountNumber.trim(),
          amount_minor: amountMinor,
          currency: selectedAccount.currency,
          description: description || 'Fund transfer',
        });
      }

      setFeedback({
        message: `${res.data.type} ${res.data.reference_number} (${formatMinorToCurrency(res.data.amount_minor, res.data.currency)}) ${
          res.replayed ? 'replayed safely via Idempotency-Key without duplicate debit/credit!' : 'executed atomically!'
        }`,
        replayed: res.replayed,
      });
      setAmountInput('');
      setDescription('');
      setIdempotencyKey(generateIdempotencyKey());
      await loadData();
    } catch (err) {
      // Preserve idempotencyKey on failure so retrying network timeouts is 100% duplicate-safe!
      setError(err instanceof Error ? err.message : 'Transaction failed');
    } finally {
      setSubmitting(false);
    }
  };

  const openReceipt = async (txId: string) => {
    try {
      const detail = await bankingApi.getTransaction(txId);
      setReceipt(detail);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load transaction receipt');
    }
  };

  return (
    <Stack spacing={3}>
      <Box>
        <Typography variant="h5">Transactions & ACID Fund Transfers</Typography>
        <Typography variant="body2" color="text.secondary">
          Execute idempotency-protected deposits, withdrawals, and deadlock-free PostgreSQL transfers
        </Typography>
      </Box>

      {error && <Alert severity="error" onClose={() => setError(null)}>{error}</Alert>}
      {feedback && (
        <Alert severity={feedback.replayed ? 'info' : 'success'} onClose={() => setFeedback(null)}>
          {feedback.message}
        </Alert>
      )}

      <Card>
        <Tabs
          value={tab}
          onChange={(_, next: TransactionType) => {
            setTab(next);
            rotateKey();
            setError(null);
          }}
          sx={{ borderBottom: '1px solid #E2E8F0', px: 2 }}
        >
          <Tab value="TRANSFER" label="Fund Transfer" />
          <Tab value="DEPOSIT" label="Deposit Funds" />
          <Tab value="WITHDRAWAL" label="Withdraw Funds" />
        </Tabs>

        <CardContent>
          <Box component="form" onSubmit={handleSubmitTransaction}>
            <Grid container spacing={2.2} alignItems="center">
              <Grid item xs={12} md={4}>
                <FormControl fullWidth required>
                  <InputLabel>{tab === 'DEPOSIT' ? 'Destination Account' : 'Source Account'}</InputLabel>
                  <Select
                    label={tab === 'DEPOSIT' ? 'Destination Account' : 'Source Account'}
                    value={sourceAccountId}
                    onChange={(e) => {
                      setSourceAccountId(e.target.value);
                      rotateKey();
                    }}
                  >
                    {accounts.map((a) => (
                      <MenuItem key={a.id} value={a.id}>
                        {a.account_number} ({a.account_type}) — {formatMinorToCurrency(a.balance_minor, a.currency)}
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
              </Grid>

              {tab === 'TRANSFER' && (
                <Grid item xs={12} md={4}>
                  <TextField
                    fullWidth
                    required
                    label="Destination Account Number"
                    placeholder="BK-000000000000"
                    value={destAccountNumber}
                    onChange={(e) => {
                      setDestAccountNumber(e.target.value);
                      rotateKey();
                    }}
                    helperText={
                      accounts.length > 1
                        ? `Tip: click an account below or paste any active BK-... number`
                        : 'Enter recipient BK-... account number'
                    }
                  />
                </Grid>
              )}

              <Grid item xs={12} sm={6} md={tab === 'TRANSFER' ? 4 : 3}>
                <TextField
                  fullWidth
                  required
                  label={`Amount (${selectedAccount?.currency ?? 'USD'})`}
                  placeholder="125.50"
                  value={amountInput}
                  onChange={(e) => {
                    setAmountInput(e.target.value);
                    rotateKey();
                  }}
                  helperText="Parsed strictly into int64 minor units (no floats)"
                />
              </Grid>

              <Grid item xs={12} sm={6} md={tab === 'TRANSFER' ? 6 : 5}>
                <TextField
                  fullWidth
                  label="Description / Memo"
                  placeholder="Invoice payment, savings transfer, etc."
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                />
              </Grid>

              <Grid item xs={12} md={tab === 'TRANSFER' ? 6 : 12}>
                <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ sm: 'center' }} spacing={1.5}>
                  <Stack direction="row" alignItems="center" spacing={0.5}>
                    <Typography variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace' }}>
                      Idempotency-Key: {idempotencyKey.slice(0, 22)}...
                    </Typography>
                    <Tooltip title="Generate fresh Idempotency-Key">
                      <IconButton size="small" onClick={rotateKey}>
                        <RotateKeyIcon fontSize="inherit" />
                      </IconButton>
                    </Tooltip>
                  </Stack>

                  <Button type="submit" variant="contained" size="large" disabled={submitting || accounts.length === 0}>
                    {submitting ? 'Processing...' : `Execute ${tab}`}
                  </Button>
                </Stack>
              </Grid>
            </Grid>

            {tab === 'TRANSFER' && accounts.length > 1 && (
              <Stack direction="row" spacing={1} flexWrap="wrap" alignItems="center" sx={{ mt: 1.5 }}>
                <Typography variant="caption" color="text.secondary">
                  Quick-fill destination from visible accounts:
                </Typography>
                {accounts
                  .filter((a) => a.id !== sourceAccountId)
                  .slice(0, 4)
                  .map((a) => (
                    <Chip
                      key={a.id}
                      size="small"
                      variant="outlined"
                      label={`${a.account_number} (${a.customer_name || a.account_type})`}
                      onClick={() => {
                        setDestAccountNumber(a.account_number);
                        rotateKey();
                      }}
                    />
                  ))}
              </Stack>
            )}
          </Box>
        </CardContent>
      </Card>

      <Card>
        <CardContent>
          <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ sm: 'center' }} spacing={2} sx={{ mb: 2.5 }}>
            <Typography variant="h6">Transaction History ({totalCount})</Typography>
            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
              <TextField
                size="small"
                label="Search Ref / Account / Memo"
                value={searchFilter}
                onChange={(e) => setSearchFilter(e.target.value)}
              />
              <FormControl size="small" sx={{ minWidth: 150 }}>
                <InputLabel>Type</InputLabel>
                <Select label="Type" value={typeFilter} onChange={(e) => setTypeFilter(e.target.value)}>
                  <MenuItem value="">All Types</MenuItem>
                  <MenuItem value="DEPOSIT">DEPOSIT</MenuItem>
                  <MenuItem value="WITHDRAWAL">WITHDRAWAL</MenuItem>
                  <MenuItem value="TRANSFER">TRANSFER</MenuItem>
                </Select>
              </FormControl>
            </Stack>
          </Stack>

          <Box sx={{ overflowX: 'auto' }}>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>Reference</TableCell>
                  <TableCell>Type</TableCell>
                  <TableCell>From</TableCell>
                  <TableCell>To</TableCell>
                  <TableCell>Description</TableCell>
                  <TableCell align="right">Amount</TableCell>
                  <TableCell>Date</TableCell>
                  <TableCell align="right">Receipt</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {transactions.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={8} align="center" sx={{ py: 4 }}>
                      No matching transactions found.
                    </TableCell>
                  </TableRow>
                ) : (
                  transactions.map((tx) => (
                    <TableRow key={tx.id} hover>
                      <TableCell sx={{ fontFamily: 'monospace', fontSize: '0.8rem' }}>{tx.reference_number}</TableCell>
                      <TableCell>
                        <Chip
                          size="small"
                          label={tx.type}
                          color={tx.type === 'DEPOSIT' ? 'success' : tx.type === 'WITHDRAWAL' ? 'error' : 'primary'}
                          variant="outlined"
                        />
                      </TableCell>
                      <TableCell sx={{ fontFamily: 'monospace' }}>{tx.source_account_number || 'EXTERNAL'}</TableCell>
                      <TableCell sx={{ fontFamily: 'monospace' }}>{tx.destination_account_number || 'EXTERNAL'}</TableCell>
                      <TableCell>{tx.description}</TableCell>
                      <TableCell align="right" sx={{ fontWeight: 700, fontVariantNumeric: 'tabular-nums' }}>
                        {formatMinorToCurrency(tx.amount_minor, tx.currency)}
                      </TableCell>
                      <TableCell>{new Date(tx.created_at).toLocaleString()}</TableCell>
                      <TableCell align="right">
                        <Button size="small" onClick={() => void openReceipt(tx.id)}>
                          Inspect
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </Box>
        </CardContent>
      </Card>

      {/* Transaction Receipt & Double-Entry Proof Modal */}
      <Dialog open={Boolean(receipt)} onClose={() => setReceipt(null)} maxWidth="md" fullWidth>
        <DialogTitle>Transaction Receipt — {receipt?.reference_number}</DialogTitle>
        <DialogContent dividers>
          {receipt && (
            <Stack spacing={2}>
              <Grid container spacing={2}>
                <Grid item xs={6} sm={3}>
                  <Typography variant="caption" color="text.secondary">Type / Status</Typography>
                  <Typography variant="body2" fontWeight={700}>{receipt.type} ({receipt.status})</Typography>
                </Grid>
                <Grid item xs={6} sm={3}>
                  <Typography variant="caption" color="text.secondary">Amount</Typography>
                  <Typography variant="body2" fontWeight={700}>
                    {formatMinorToCurrency(receipt.amount_minor, receipt.currency)} ({receipt.amount_minor} minor)
                  </Typography>
                </Grid>
                <Grid item xs={12} sm={6}>
                  <Typography variant="caption" color="text.secondary">Idempotency Key</Typography>
                  <Typography variant="body2" sx={{ fontFamily: 'monospace', wordBreak: 'break-all' }}>
                    {receipt.idempotency_key}
                  </Typography>
                </Grid>
              </Grid>

              {receipt.ledger_entries && receipt.ledger_entries.length > 0 && (
                <>
                  <Typography variant="subtitle2" sx={{ mt: 1 }}>
                    Immutable Ledger Balance Transitions
                  </Typography>
                  <Table size="small">
                    <TableHead>
                      <TableRow>
                        <TableCell>Account</TableCell>
                        <TableCell>Entry</TableCell>
                        <TableCell align="right">Before</TableCell>
                        <TableCell align="right">Amount</TableCell>
                        <TableCell align="right">After</TableCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {receipt.ledger_entries.map((le) => (
                        <TableRow key={le.id}>
                          <TableCell sx={{ fontFamily: 'monospace' }}>{le.account_number}</TableCell>
                          <TableCell>{le.entry_type}</TableCell>
                          <TableCell align="right">{formatMinorToCurrency(le.balance_before_minor, le.currency)}</TableCell>
                          <TableCell align="right" sx={{ fontWeight: 700 }}>
                            {formatMinorToCurrency(le.amount_minor, le.currency)}
                          </TableCell>
                          <TableCell align="right">{formatMinorToCurrency(le.balance_after_minor, le.currency)}</TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </>
              )}
            </Stack>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setReceipt(null)}>Close</Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
};
