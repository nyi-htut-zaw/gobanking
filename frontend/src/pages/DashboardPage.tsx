import React, { useCallback, useEffect, useState } from 'react';
import {
  AccountBalanceWallet as BalanceIcon,
  ArrowDownward as DepositIcon,
  ArrowUpward as WithdrawIcon,
  Refresh as RefreshIcon,
  SwapHoriz as TransferIcon,
} from '@mui/icons-material';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Grid,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from '@mui/material';
import { useNavigate } from 'react-router-dom';
import { bankingApi } from '../api/client';
import type { DailyVolumePoint, DashboardSummary } from '../types/banking';
import { formatMinorToCurrency } from '../utils/money';

export const DashboardPage: React.FC = () => {
  const navigate = useNavigate();
  const [summary, setSummary] = useState<DashboardSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const loadDashboard = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await bankingApi.getDashboardSummary(14, 'USD');
      setSummary(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load dashboard');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadDashboard();
  }, [loadDashboard]);

  if (loading && !summary) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 8 }}>
        <CircularProgress />
      </Box>
    );
  }

  return (
    <Stack spacing={3}>
      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ sm: 'center' }} spacing={1.5}>
        <Box>
          <Typography variant="h5">
            {summary?.scope === 'BANK_WIDE' ? 'Institutional Operations Dashboard' : 'Personal Banking Overview'}
          </Typography>
          <Typography variant="body2" color="text.secondary">
            All monetary balances & 14-day transaction volumes computed in exact integer minor units ({summary?.currency ?? 'USD'})
          </Typography>
        </Box>
        <Stack direction="row" spacing={1.5}>
          <Button variant="outlined" startIcon={<RefreshIcon />} onClick={() => void loadDashboard()}>
            Refresh
          </Button>
          <Button variant="contained" onClick={() => navigate('/transactions')}>
            New Transaction
          </Button>
        </Stack>
      </Stack>

      {error && <Alert severity="error">{error}</Alert>}

      {summary && (
        <>
          <Grid container spacing={2.5}>
            <Grid item xs={12} sm={6} lg={3}>
              <KpiCard
                title={summary.scope === 'BANK_WIDE' ? 'Total Bank Liquidity' : 'Total Account Balance'}
                value={formatMinorToCurrency(summary.total_balance_minor, summary.currency)}
                subtitle={`${summary.active_accounts} active / ${summary.total_accounts} accounts`}
                icon={<BalanceIcon />}
                accent="#0B2545"
              />
            </Grid>
            <Grid item xs={12} sm={6} lg={3}>
              <KpiCard
                title={`Deposits (${summary.window_days}d)`}
                value={formatMinorToCurrency(summary.total_deposits_volume_minor, summary.currency)}
                subtitle="Completed credit inflows"
                icon={<DepositIcon />}
                accent="#0E7C66"
              />
            </Grid>
            <Grid item xs={12} sm={6} lg={3}>
              <KpiCard
                title={`Withdrawals (${summary.window_days}d)`}
                value={formatMinorToCurrency(summary.total_withdrawals_volume_minor, summary.currency)}
                subtitle="Completed debit outflows"
                icon={<WithdrawIcon />}
                accent="#C53030"
              />
            </Grid>
            <Grid item xs={12} sm={6} lg={3}>
              <KpiCard
                title={`Fund Transfers (${summary.window_days}d)`}
                value={formatMinorToCurrency(summary.total_transfers_volume_minor, summary.currency)}
                subtitle={`${summary.transaction_count_window} total transactions`}
                icon={<TransferIcon />}
                accent="#134074"
              />
            </Grid>
          </Grid>

          <Grid container spacing={2.5}>
            <Grid item xs={12} lg={8}>
              <Card sx={{ height: '100%' }}>
                <CardContent>
                  <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 2 }}>
                    <Typography variant="h6">14-Day Transaction Volume ({summary.currency})</Typography>
                    <Stack direction="row" spacing={1.5}>
                      <LegendDot color="#0E7C66" label="Deposits" />
                      <LegendDot color="#C53030" label="Withdrawals" />
                      <LegendDot color="#134074" label="Transfers" />
                    </Stack>
                  </Stack>
                  <VolumeBarChart points={summary.daily_volume} currency={summary.currency} />
                </CardContent>
              </Card>
            </Grid>

            <Grid item xs={12} lg={4}>
              <Card sx={{ height: '100%' }}>
                <CardContent>
                  <Typography variant="h6" sx={{ mb: 2 }}>
                    Platform Health & Compliance
                  </Typography>
                  <Stack spacing={2}>
                    <MetricRow label="Reporting Scope" value={summary.scope === 'BANK_WIDE' ? 'Bank-Wide (Staff)' : 'Customer Portfolio'} />
                    <MetricRow label="Verified KYC Customers" value={`${summary.verified_customers} / ${summary.total_customers}`} />
                    <MetricRow label="Active Bank Accounts" value={String(summary.active_accounts)} />
                    <MetricRow label="Frozen Accounts" value={String(summary.frozen_accounts)} />
                    <MetricRow label="Monetary Precision" value="64-bit Integer Minor Units" />
                    <MetricRow label="Transfer Isolation" value="PostgreSQL Sorted FOR UPDATE" />
                  </Stack>
                </CardContent>
              </Card>
            </Grid>
          </Grid>

          <Card>
            <CardContent>
              <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 2 }}>
                <Typography variant="h6">Recent Completed Transactions</Typography>
                <Button size="small" onClick={() => navigate('/transactions')}>
                  View Full History
                </Button>
              </Stack>
              <Box sx={{ overflowX: 'auto' }}>
                <Table size="small">
                  <TableHead>
                    <TableRow>
                      <TableCell>Reference</TableCell>
                      <TableCell>Type</TableCell>
                      <TableCell>Source Account</TableCell>
                      <TableCell>Destination Account</TableCell>
                      <TableCell>Description</TableCell>
                      <TableCell align="right">Amount</TableCell>
                      <TableCell>Timestamp</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {summary.recent_transactions.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={7} align="center" sx={{ py: 4 }}>
                          No transactions recorded yet.
                        </TableCell>
                      </TableRow>
                    ) : (
                      summary.recent_transactions.map((tx) => (
                        <TableRow key={tx.id} hover>
                          <TableCell sx={{ fontFamily: 'monospace', fontSize: '0.82rem' }}>{tx.reference_number}</TableCell>
                          <TableCell>
                            <Chip
                              size="small"
                              label={tx.type}
                              color={tx.type === 'DEPOSIT' ? 'success' : tx.type === 'WITHDRAWAL' ? 'error' : 'primary'}
                              variant="outlined"
                            />
                          </TableCell>
                          <TableCell sx={{ fontFamily: 'monospace' }}>{tx.source_account_number || '—'}</TableCell>
                          <TableCell sx={{ fontFamily: 'monospace' }}>{tx.destination_account_number || '—'}</TableCell>
                          <TableCell>{tx.description}</TableCell>
                          <TableCell align="right" sx={{ fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>
                            {formatMinorToCurrency(tx.amount_minor, tx.currency)}
                          </TableCell>
                          <TableCell>{new Date(tx.created_at).toLocaleString()}</TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </Box>
            </CardContent>
          </Card>
        </>
      )}
    </Stack>
  );
};

const KpiCard: React.FC<{
  title: string;
  value: string;
  subtitle: string;
  icon: React.ReactNode;
  accent: string;
}> = ({ title, value, subtitle, icon, accent }) => (
  <Card sx={{ height: '100%', borderTop: `4px solid ${accent}` }}>
    <CardContent>
      <Stack direction="row" justifyContent="space-between" alignItems="flex-start">
        <Box>
          <Typography variant="body2" color="text.secondary" gutterBottom>
            {title}
          </Typography>
          <Typography variant="h5" sx={{ fontVariantNumeric: 'tabular-nums', my: 0.5 }}>
            {value}
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {subtitle}
          </Typography>
        </Box>
        <Box
          sx={{
            p: 1,
            borderRadius: 2,
            bgcolor: `${accent}14`,
            color: accent,
            display: 'flex',
          }}
        >
          {icon}
        </Box>
      </Stack>
    </CardContent>
  </Card>
);

const LegendDot: React.FC<{ color: string; label: string }> = ({ color, label }) => (
  <Stack direction="row" spacing={0.75} alignItems="center">
    <Box sx={{ width: 10, height: 10, borderRadius: '50%', bgcolor: color }} />
    <Typography variant="caption" color="text.secondary">
      {label}
    </Typography>
  </Stack>
);

const MetricRow: React.FC<{ label: string; value: string }> = ({ label, value }) => (
  <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ py: 0.75, borderBottom: '1px dashed #E2E8F0' }}>
    <Typography variant="body2" color="text.secondary">
      {label}
    </Typography>
    <Typography variant="body2" fontWeight={600}>
      {value}
    </Typography>
  </Stack>
);

const VolumeBarChart: React.FC<{ points: DailyVolumePoint[]; currency: string }> = ({ points, currency }) => {
  const maxMinor = Math.max(
    1,
    ...points.flatMap((p) => [p.deposits_minor, p.withdrawals_minor, p.transfers_minor]),
  );

  return (
    <Box sx={{ display: 'flex', alignItems: 'flex-end', gap: 1, height: 210, pt: 2, px: 1, overflowX: 'auto' }}>
      {points.map((pt) => {
        const depPct = Math.round((pt.deposits_minor * 100) / maxMinor);
        const wdPct = Math.round((pt.withdrawals_minor * 100) / maxMinor);
        const tfPct = Math.round((pt.transfers_minor * 100) / maxMinor);
        const shortDate = pt.date.slice(5);

        return (
          <Tooltip
            key={pt.date}
            title={`${pt.date} | Deposits: ${formatMinorToCurrency(pt.deposits_minor, currency)} | Withdrawals: ${formatMinorToCurrency(pt.withdrawals_minor, currency)} | Transfers: ${formatMinorToCurrency(pt.transfers_minor, currency)}`}
          >
            <Stack alignItems="center" sx={{ flex: 1, minWidth: 36, height: '100%', justifyContent: 'flex-end' }}>
              <Stack direction="row" alignItems="flex-end" spacing={0.4} sx={{ height: 165, width: '100%', justifyContent: 'center' }}>
                <Box sx={{ width: 8, height: `${Math.max(depPct, pt.deposits_minor > 0 ? 6 : 2)}%`, bgcolor: '#0E7C66', borderRadius: '3px 3px 0 0' }} />
                <Box sx={{ width: 8, height: `${Math.max(wdPct, pt.withdrawals_minor > 0 ? 6 : 2)}%`, bgcolor: '#C53030', borderRadius: '3px 3px 0 0' }} />
                <Box sx={{ width: 8, height: `${Math.max(tfPct, pt.transfers_minor > 0 ? 6 : 2)}%`, bgcolor: '#134074', borderRadius: '3px 3px 0 0' }} />
              </Stack>
              <Typography variant="caption" color="text.secondary" sx={{ mt: 0.75, fontSize: '0.7rem' }}>
                {shortDate}
              </Typography>
            </Stack>
          </Tooltip>
        );
      })}
    </Box>
  );
};
