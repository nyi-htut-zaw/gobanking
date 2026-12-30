import React, { useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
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
import type { Account, AccountStatement, DailyVolumePoint } from '../types/banking';
import { formatMinorToCurrency } from '../utils/money';

export const ReportsPage: React.FC = () => {
  const today = new Date().toISOString().slice(0, 10);
  const thirtyDaysAgo = new Date(Date.now() - 29 * 86400000).toISOString().slice(0, 10);

  const [accounts, setAccounts] = useState<Account[]>([]);
  const [selectedAccountId, setSelectedAccountId] = useState('');
  const [fromDate, setFromDate] = useState(thirtyDaysAgo);
  const [toDate, setToDate] = useState(today);
  const [statement, setStatement] = useState<AccountStatement | null>(null);
  const [dailyVolume, setDailyVolume] = useState<DailyVolumePoint[]>([]);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    Promise.all([
      bankingApi.listAccounts({ page: 1, page_size: 100 }),
      bankingApi.getDailyVolume({ from: thirtyDaysAgo, to: today, currency: 'USD' }),
    ])
      .then(([acctRes, volRes]) => {
        setAccounts(acctRes.items);
        setDailyVolume(volRes);
        if (acctRes.items.length > 0) {
          setSelectedAccountId(acctRes.items[0].id);
        }
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'Failed to load reporting data'));
  }, [thirtyDaysAgo, today]);

  const generateStatement = async () => {
    if (!selectedAccountId) return;
    setError(null);
    try {
      const [stmt, vol] = await Promise.all([
        bankingApi.getAccountStatement(selectedAccountId, { from: fromDate, to: toDate }),
        bankingApi.getDailyVolume({ from: fromDate, to: toDate, currency: 'USD' }),
      ]);
      setStatement(stmt);
      setDailyVolume(vol);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to generate statement');
    }
  };

  return (
    <Stack spacing={3}>
      <Box>
        <Typography variant="h5">Account Statements & Financial Reports</Typography>
        <Typography variant="body2" color="text.secondary">
          Generate ledger-verified opening/closing statements and daily settlement volume reports
        </Typography>
      </Box>

      {error && <Alert severity="error">{error}</Alert>}

      <Card>
        <CardContent>
          <Grid container spacing={2} alignItems="center">
            <Grid item xs={12} md={4}>
              <FormControl fullWidth size="small">
                <InputLabel>Bank Account</InputLabel>
                <Select
                  label="Bank Account"
                  value={selectedAccountId}
                  onChange={(e) => setSelectedAccountId(e.target.value)}
                >
                  {accounts.map((a) => (
                    <MenuItem key={a.id} value={a.id}>
                      {a.account_number} ({a.account_type} — {formatMinorToCurrency(a.balance_minor, a.currency)})
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            </Grid>
            <Grid item xs={6} md={3}>
              <TextField
                size="small"
                type="date"
                label="From Date"
                fullWidth
                InputLabelProps={{ shrink: true }}
                value={fromDate}
                onChange={(e) => setFromDate(e.target.value)}
              />
            </Grid>
            <Grid item xs={6} md={3}>
              <TextField
                size="small"
                type="date"
                label="To Date"
                fullWidth
                InputLabelProps={{ shrink: true }}
                value={toDate}
                onChange={(e) => setToDate(e.target.value)}
              />
            </Grid>
            <Grid item xs={12} md={2}>
              <Button variant="contained" fullWidth onClick={() => void generateStatement()} disabled={!selectedAccountId}>
                Run Report
              </Button>
            </Grid>
          </Grid>
        </CardContent>
      </Card>

      {statement && (
        <Card>
          <CardContent>
            <Typography variant="h6" gutterBottom>
              Official Statement — {statement.account.account_number} ({statement.account.account_type})
            </Typography>
            <Grid container spacing={2} sx={{ mb: 2.5 }}>
              <Grid item xs={6} sm={3}>
                <Typography variant="caption" color="text.secondary">Opening Balance</Typography>
                <Typography variant="subtitle1" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                  {formatMinorToCurrency(statement.opening_balance_minor, statement.account.currency)}
                </Typography>
              </Grid>
              <Grid item xs={6} sm={3}>
                <Typography variant="caption" color="text.secondary">Total Credits (+)</Typography>
                <Typography variant="subtitle1" color="success.main" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                  +{formatMinorToCurrency(statement.total_credits_minor, statement.account.currency)}
                </Typography>
              </Grid>
              <Grid item xs={6} sm={3}>
                <Typography variant="caption" color="text.secondary">Total Debits (−)</Typography>
                <Typography variant="subtitle1" color="error.main" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                  −{formatMinorToCurrency(statement.total_debits_minor, statement.account.currency)}
                </Typography>
              </Grid>
              <Grid item xs={6} sm={3}>
                <Typography variant="caption" color="text.secondary">Closing Balance</Typography>
                <Typography variant="subtitle1" fontWeight={700} sx={{ fontVariantNumeric: 'tabular-nums' }}>
                  {formatMinorToCurrency(statement.closing_balance_minor, statement.account.currency)}
                </Typography>
              </Grid>
            </Grid>

            <Box sx={{ overflowX: 'auto' }}>
              <Table size="small">
                <TableHead>
                  <TableRow>
                    <TableCell>Date</TableCell>
                    <TableCell>Reference</TableCell>
                    <TableCell>Description</TableCell>
                    <TableCell>Entry</TableCell>
                    <TableCell align="right">Amount</TableCell>
                    <TableCell align="right">Running Balance</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {statement.entries.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} align="center">
                        No ledger activity in selected period.
                      </TableCell>
                    </TableRow>
                  ) : (
                    statement.entries.map((le) => (
                      <TableRow key={le.id}>
                        <TableCell>{new Date(le.created_at).toLocaleString()}</TableCell>
                        <TableCell sx={{ fontFamily: 'monospace' }}>{le.reference_number}</TableCell>
                        <TableCell>{le.description}</TableCell>
                        <TableCell>
                          <Chip
                            size="small"
                            label={le.entry_type}
                            color={le.entry_type === 'CREDIT' ? 'success' : 'error'}
                            variant="outlined"
                          />
                        </TableCell>
                        <TableCell align="right" sx={{ fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>
                          {le.entry_type === 'CREDIT' ? '+' : '−'}
                          {formatMinorToCurrency(le.amount_minor, le.currency)}
                        </TableCell>
                        <TableCell align="right" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                          {formatMinorToCurrency(le.balance_after_minor, le.currency)}
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </Box>
          </CardContent>
        </Card>
      )}

      <Card>
        <CardContent>
          <Typography variant="h6" sx={{ mb: 2 }}>
            Daily Settlement Volume Summary (USD)
          </Typography>
          <Box sx={{ overflowX: 'auto', maxHeight: 340 }}>
            <Table size="small" stickyHeader>
              <TableHead>
                <TableRow>
                  <TableCell>Date (UTC)</TableCell>
                  <TableCell align="right">Deposits</TableCell>
                  <TableCell align="right">Withdrawals</TableCell>
                  <TableCell align="right">Transfers</TableCell>
                  <TableCell align="right">Tx Count</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {[...dailyVolume].reverse().map((pt) => (
                  <TableRow key={pt.date} hover>
                    <TableCell sx={{ fontFamily: 'monospace' }}>{pt.date}</TableCell>
                    <TableCell align="right" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                      {formatMinorToCurrency(pt.deposits_minor, pt.currency)}
                    </TableCell>
                    <TableCell align="right" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                      {formatMinorToCurrency(pt.withdrawals_minor, pt.currency)}
                    </TableCell>
                    <TableCell align="right" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                      {formatMinorToCurrency(pt.transfers_minor, pt.currency)}
                    </TableCell>
                    <TableCell align="right">{pt.tx_count}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Box>
        </CardContent>
      </Card>
    </Stack>
  );
};
