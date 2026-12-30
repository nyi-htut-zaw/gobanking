import React, { useCallback, useEffect, useState } from 'react';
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
import type { AuditLog } from '../types/banking';

export const AuditLogsPage: React.FC = () => {
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [entityType, setEntityType] = useState('');
  const [actionFilter, setActionFilter] = useState('');
  const [selectedLog, setSelectedLog] = useState<AuditLog | null>(null);
  const [error, setError] = useState<string | null>(null);

  const loadLogs = useCallback(async () => {
    setError(null);
    try {
      const res = await bankingApi.listAuditLogs({
        entity_type: entityType || undefined,
        action: actionFilter || undefined,
        page: 1,
        page_size: 50,
      });
      setLogs(res.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load audit trail');
    }
  }, [entityType, actionFilter]);

  useEffect(() => {
    void loadLogs();
  }, [loadLogs]);

  return (
    <Stack spacing={3}>
      <Box>
        <Typography variant="h5">Immutable Security & Financial Audit Trail</Typography>
        <Typography variant="body2" color="text.secondary">
          Append-only PostgreSQL audit logs protected by database immutability triggers (BEFORE UPDATE OR DELETE)
        </Typography>
      </Box>

      {error && <Alert severity="error">{error}</Alert>}

      <Card>
        <CardContent>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ mb: 2.5 }}>
            <FormControl size="small" sx={{ minWidth: 180 }}>
              <InputLabel>Entity Type</InputLabel>
              <Select label="Entity Type" value={entityType} onChange={(e) => setEntityType(e.target.value)}>
                <MenuItem value="">All Entities</MenuItem>
                <MenuItem value="USER">USER</MenuItem>
                <MenuItem value="CUSTOMER">CUSTOMER</MenuItem>
                <MenuItem value="ACCOUNT">ACCOUNT</MenuItem>
                <MenuItem value="TRANSACTION">TRANSACTION</MenuItem>
              </Select>
            </FormControl>
            <TextField
              size="small"
              label="Filter by Action (e.g. TRANSACTION_TRANSFER)"
              value={actionFilter}
              onChange={(e) => setActionFilter(e.target.value)}
              sx={{ minWidth: 300 }}
            />
          </Stack>

          <Box sx={{ overflowX: 'auto' }}>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>Timestamp</TableCell>
                  <TableCell>Action</TableCell>
                  <TableCell>Entity</TableCell>
                  <TableCell>Actor Role</TableCell>
                  <TableCell>IP Address</TableCell>
                  <TableCell align="right">Payload</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {logs.map((log) => (
                  <TableRow key={log.id} hover>
                    <TableCell>{new Date(log.created_at).toLocaleString()}</TableCell>
                    <TableCell sx={{ fontFamily: 'monospace', fontWeight: 600 }}>{log.action}</TableCell>
                    <TableCell>
                      <Chip size="small" label={log.entity_type} variant="outlined" />
                    </TableCell>
                    <TableCell>{log.actor_role || 'SYSTEM'}</TableCell>
                    <TableCell sx={{ fontFamily: 'monospace' }}>{log.ip_address || '—'}</TableCell>
                    <TableCell align="right">
                      <Button size="small" onClick={() => setSelectedLog(log)}>
                        JSON Diff
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Box>
        </CardContent>
      </Card>

      <Dialog open={Boolean(selectedLog)} onClose={() => setSelectedLog(null)} maxWidth="md" fullWidth>
        <DialogTitle>Audit Event Snapshot — {selectedLog?.action}</DialogTitle>
        <DialogContent dividers>
          {selectedLog && (
            <Stack spacing={2}>
              <Typography variant="caption" sx={{ fontFamily: 'monospace' }}>
                Audit ID: {selectedLog.id} | Entity ID: {selectedLog.entity_id ?? 'N/A'} | Request ID: {selectedLog.request_id || 'N/A'}
              </Typography>
              <Box>
                <Typography variant="subtitle2">Old Values (Before Mutation)</Typography>
                <Box component="pre" sx={{ bgcolor: '#F8FAFC', p: 1.5, borderRadius: 2, overflowX: 'auto', fontSize: '0.8rem' }}>
                  {JSON.stringify(selectedLog.old_values ?? null, null, 2)}
                </Box>
              </Box>
              <Box>
                <Typography variant="subtitle2">New Values (After Mutation)</Typography>
                <Box component="pre" sx={{ bgcolor: '#F8FAFC', p: 1.5, borderRadius: 2, overflowX: 'auto', fontSize: '0.8rem' }}>
                  {JSON.stringify(selectedLog.new_values ?? null, null, 2)}
                </Box>
              </Box>
            </Stack>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setSelectedLog(null)}>Close</Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
};
