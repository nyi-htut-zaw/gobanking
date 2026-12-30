import React, { useCallback, useEffect, useState } from 'react';
import { PersonAdd as AddCustomerIcon } from '@mui/icons-material';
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
import type { Customer, KYCStatus } from '../types/banking';

export const CustomersPage: React.FC = () => {
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [search, setSearch] = useState('');
  const [kycFilter, setKycFilter] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<string | null>(null);

  // Onboard customer modal
  const [openCreate, setOpenCreate] = useState(false);
  const [firstName, setFirstName] = useState('');
  const [lastName, setLastName] = useState('');
  const [email, setEmail] = useState('');
  const [phone, setPhone] = useState('');
  const [address, setAddress] = useState('');
  const [initialKyc, setInitialKyc] = useState<KYCStatus>('VERIFIED');

  // KYC review modal
  const [kycTarget, setKycTarget] = useState<Customer | null>(null);
  const [nextKyc, setNextKyc] = useState<KYCStatus>('VERIFIED');
  const [kycNotes, setKycNotes] = useState('');

  const loadCustomers = useCallback(async () => {
    setError(null);
    try {
      const res = await bankingApi.listCustomers({
        search: search || undefined,
        kyc_status: kycFilter || undefined,
        page: 1,
        page_size: 50,
      });
      setCustomers(res.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load customers');
    }
  }, [search, kycFilter]);

  useEffect(() => {
    void loadCustomers();
  }, [loadCustomers]);

  const handleCreateCustomer = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      const created = await bankingApi.createCustomer({
        first_name: firstName,
        last_name: lastName,
        email,
        phone,
        address,
        kyc_status: initialKyc,
      });
      setOpenCreate(false);
      setFirstName('');
      setLastName('');
      setEmail('');
      setPhone('');
      setAddress('');
      setFeedback(`Onboarded customer ${created.first_name} ${created.last_name} (${created.customer_number})`);
      await loadCustomers();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create customer');
    }
  };

  const handleUpdateKyc = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!kycTarget) return;
    setError(null);
    try {
      const updated = await bankingApi.updateCustomerKYC(kycTarget.id, nextKyc, kycNotes);
      setKycTarget(null);
      setKycNotes('');
      setFeedback(`Updated KYC status for ${updated.customer_number} to ${updated.kyc_status}`);
      await loadCustomers();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update KYC status');
    }
  };

  return (
    <Stack spacing={3}>
      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ sm: 'center' }} spacing={1.5}>
        <Box>
          <Typography variant="h5">Customer Directory & KYC Compliance</Typography>
          <Typography variant="body2" color="text.secondary">
            Onboard branch walk-in customers and manage Know-Your-Customer identity verification
          </Typography>
        </Box>
        <Button variant="contained" startIcon={<AddCustomerIcon />} onClick={() => setOpenCreate(true)}>
          Onboard Customer
        </Button>
      </Stack>

      {error && <Alert severity="error" onClose={() => setError(null)}>{error}</Alert>}
      {feedback && <Alert severity="success" onClose={() => setFeedback(null)}>{feedback}</Alert>}

      <Card>
        <CardContent>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ mb: 2.5 }}>
            <TextField
              size="small"
              label="Search Name, Email, Phone, or CUST-#"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              sx={{ minWidth: 280 }}
            />
            <FormControl size="small" sx={{ minWidth: 180 }}>
              <InputLabel>KYC Status</InputLabel>
              <Select label="KYC Status" value={kycFilter} onChange={(e) => setKycFilter(e.target.value)}>
                <MenuItem value="">All KYC States</MenuItem>
                <MenuItem value="VERIFIED">VERIFIED</MenuItem>
                <MenuItem value="PENDING">PENDING</MenuItem>
                <MenuItem value="REJECTED">REJECTED</MenuItem>
              </Select>
            </FormControl>
          </Stack>

          <Box sx={{ overflowX: 'auto' }}>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>Customer #</TableCell>
                  <TableCell>Full Name</TableCell>
                  <TableCell>Email & Phone</TableCell>
                  <TableCell>KYC Status</TableCell>
                  <TableCell>Status</TableCell>
                  <TableCell>Joined</TableCell>
                  <TableCell align="right">Compliance</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {customers.map((c) => (
                  <TableRow key={c.id} hover>
                    <TableCell sx={{ fontFamily: 'monospace', fontWeight: 600 }}>{c.customer_number}</TableCell>
                    <TableCell sx={{ fontWeight: 600 }}>{c.first_name} {c.last_name}</TableCell>
                    <TableCell>
                      <Typography variant="body2">{c.email}</Typography>
                      <Typography variant="caption" color="text.secondary">{c.phone}</Typography>
                    </TableCell>
                    <TableCell>
                      <Chip
                        size="small"
                        label={c.kyc_status}
                        color={c.kyc_status === 'VERIFIED' ? 'success' : c.kyc_status === 'PENDING' ? 'warning' : 'error'}
                      />
                    </TableCell>
                    <TableCell>{c.status}</TableCell>
                    <TableCell>{new Date(c.created_at).toLocaleDateString()}</TableCell>
                    <TableCell align="right">
                      <Button
                        size="small"
                        variant="outlined"
                        onClick={() => {
                          setKycTarget(c);
                          setNextKyc(c.kyc_status === 'VERIFIED' ? 'VERIFIED' : 'VERIFIED');
                        }}
                      >
                        Review KYC
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Box>
        </CardContent>
      </Card>

      {/* Onboard Customer Dialog */}
      <Dialog open={openCreate} onClose={() => setOpenCreate(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Onboard Walk-In Customer</DialogTitle>
        <Box component="form" onSubmit={handleCreateCustomer}>
          <DialogContent>
            <Grid container spacing={2} sx={{ mt: 0.2 }}>
              <Grid item xs={12} sm={6}>
                <TextField label="First Name" required fullWidth value={firstName} onChange={(e) => setFirstName(e.target.value)} />
              </Grid>
              <Grid item xs={12} sm={6}>
                <TextField label="Last Name" required fullWidth value={lastName} onChange={(e) => setLastName(e.target.value)} />
              </Grid>
              <Grid item xs={12} sm={6}>
                <TextField label="Email" type="email" required fullWidth value={email} onChange={(e) => setEmail(e.target.value)} />
              </Grid>
              <Grid item xs={12} sm={6}>
                <TextField label="Phone" required fullWidth value={phone} onChange={(e) => setPhone(e.target.value)} />
              </Grid>
              <Grid item xs={12}>
                <TextField label="Address" fullWidth value={address} onChange={(e) => setAddress(e.target.value)} />
              </Grid>
              <Grid item xs={12}>
                <FormControl fullWidth>
                  <InputLabel>Initial KYC Status</InputLabel>
                  <Select label="Initial KYC Status" value={initialKyc} onChange={(e) => setInitialKyc(e.target.value as KYCStatus)}>
                    <MenuItem value="VERIFIED">VERIFIED (ID Verified In-Branch)</MenuItem>
                    <MenuItem value="PENDING">PENDING (Awaiting Document Review)</MenuItem>
                  </Select>
                </FormControl>
              </Grid>
            </Grid>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setOpenCreate(false)}>Cancel</Button>
            <Button type="submit" variant="contained">Create Customer</Button>
          </DialogActions>
        </Box>
      </Dialog>

      {/* Update KYC Status Dialog */}
      <Dialog open={Boolean(kycTarget)} onClose={() => setKycTarget(null)} maxWidth="xs" fullWidth>
        <DialogTitle>KYC Decision — {kycTarget?.customer_number}</DialogTitle>
        <Box component="form" onSubmit={handleUpdateKyc}>
          <DialogContent>
            <Stack spacing={2} sx={{ mt: 0.5 }}>
              <FormControl fullWidth>
                <InputLabel>KYC Verification Status</InputLabel>
                <Select label="KYC Verification Status" value={nextKyc} onChange={(e) => setNextKyc(e.target.value as KYCStatus)}>
                  <MenuItem value="VERIFIED">VERIFIED</MenuItem>
                  <MenuItem value="PENDING">PENDING</MenuItem>
                  <MenuItem value="REJECTED">REJECTED</MenuItem>
                </Select>
              </FormControl>
              <TextField
                label="Audit Review Notes"
                multiline
                rows={3}
                fullWidth
                placeholder="Document reference or verification notes..."
                value={kycNotes}
                onChange={(e) => setKycNotes(e.target.value)}
              />
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setKycTarget(null)}>Cancel</Button>
            <Button type="submit" variant="contained">Record KYC Decision</Button>
          </DialogActions>
        </Box>
      </Dialog>
    </Stack>
  );
};
