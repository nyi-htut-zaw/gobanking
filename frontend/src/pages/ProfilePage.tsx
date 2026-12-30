import React, { useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Grid,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import { bankingApi } from '../api/client';
import type { Customer } from '../types/banking';

export const ProfilePage: React.FC = () => {
  const [customer, setCustomer] = useState<Customer | null>(null);
  const [phone, setPhone] = useState('');
  const [address, setAddress] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<string | null>(null);

  useEffect(() => {
    bankingApi
      .getMyCustomerProfile()
      .then((c) => {
        setCustomer(c);
        setPhone(c.phone);
        setAddress(c.address);
      })
      .catch((err) => setError(err instanceof Error ? err.message : 'Failed to load profile'));
  }, []);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    setFeedback(null);
    try {
      const updated = await bankingApi.updateMyCustomerProfile({ phone, address });
      setCustomer(updated);
      setFeedback('Contact profile updated and logged in audit history.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Update failed');
    } finally {
      setSaving(false);
    }
  };

  return (
    <Stack spacing={3} maxWidth={720}>
      <Box>
        <Typography variant="h5">My Banking Profile</Typography>
        <Typography variant="body2" color="text.secondary">
          Inspect your KYC verification standing and update contact details
        </Typography>
      </Box>

      {error && <Alert severity="error">{error}</Alert>}
      {feedback && <Alert severity="success">{feedback}</Alert>}

      {customer && (
        <Card>
          <CardContent>
            <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 3 }}>
              <Box>
                <Typography variant="h6">
                  {customer.first_name} {customer.last_name}
                </Typography>
                <Typography variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace' }}>
                  {customer.customer_number} • {customer.email}
                </Typography>
              </Box>
              <Chip
                label={`KYC: ${customer.kyc_status}`}
                color={customer.kyc_status === 'VERIFIED' ? 'success' : 'warning'}
              />
            </Stack>

            <Box component="form" onSubmit={handleSave}>
              <Grid container spacing={2}>
                <Grid item xs={12} sm={6}>
                  <TextField label="Phone Number" required fullWidth value={phone} onChange={(e) => setPhone(e.target.value)} />
                </Grid>
                <Grid item xs={12}>
                  <TextField
                    label="Residential Address"
                    fullWidth
                    multiline
                    rows={2}
                    value={address}
                    onChange={(e) => setAddress(e.target.value)}
                  />
                </Grid>
                <Grid item xs={12}>
                  <Button type="submit" variant="contained" disabled={saving}>
                    {saving ? 'Saving...' : 'Save Contact Details'}
                  </Button>
                </Grid>
              </Grid>
            </Box>
          </CardContent>
        </Card>
      )}
    </Stack>
  );
};
