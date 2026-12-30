import React, { useState } from 'react';
import { AccountBalance as BankIcon } from '@mui/icons-material';
import {
  Alert,
  Avatar,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Container,
  Divider,
  Link,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import { Link as RouterLink, useNavigate } from 'react-router-dom';
import { useAuth } from '../context/AuthContext';

const DEMO_USERS = [
  { label: 'Admin', email: 'admin@gobanking.local', pass: 'Admin@123456' },
  { label: 'Teller', email: 'teller@gobanking.local', pass: 'Teller@123456' },
  { label: 'Alice (Customer)', email: 'alice@gobanking.local', pass: 'Customer@123456' },
  { label: 'Bob (Customer)', email: 'bob@gobanking.local', pass: 'Customer@123456' },
];

export const LoginPage: React.FC = () => {
  const { login } = useAuth();
  const navigate = useNavigate();

  const [email, setEmail] = useState('admin@gobanking.local');
  const [password, setPassword] = useState('Admin@123456');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await login(email, password);
      navigate('/');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Sign-in failed');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Box
      sx={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        background: 'linear-gradient(135deg, #061529 0%, #0B2545 55%, #0E7C66 100%)',
        py: 4,
      }}
    >
      <Container maxWidth="sm">
        <Card sx={{ borderRadius: 3, p: { xs: 1, sm: 2 } }}>
          <CardContent>
            <Stack alignItems="center" spacing={1.5} sx={{ mb: 3 }}>
              <Avatar sx={{ bgcolor: 'primary.main', width: 52, height: 52 }}>
                <BankIcon />
              </Avatar>
              <Typography variant="h5">GoBanking Core Portal</Typography>
              <Typography variant="body2" color="text.secondary" textAlign="center">
                Enterprise ACID Transaction Management & Double-Entry Ledger System
              </Typography>
            </Stack>

            {error && (
              <Alert severity="error" sx={{ mb: 2.5 }}>
                {error}
              </Alert>
            )}

            <Box component="form" onSubmit={handleSubmit}>
              <Stack spacing={2.2}>
                <TextField
                  label="Email Address"
                  type="email"
                  required
                  fullWidth
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                />
                <TextField
                  label="Password"
                  type="password"
                  required
                  fullWidth
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
                <Button type="submit" variant="contained" size="large" disabled={submitting} fullWidth>
                  {submitting ? 'Authenticating...' : 'Sign In'}
                </Button>
              </Stack>
            </Box>

            <Divider sx={{ my: 3 }}>
              <Typography variant="caption" color="text.secondary">
                SEEDED DEMO ACCOUNTS (ONE-CLICK FILL)
              </Typography>
            </Divider>

            <Stack direction="row" flexWrap="wrap" gap={1} justifyContent="center">
              {DEMO_USERS.map((demo) => (
                <Chip
                  key={demo.email}
                  label={demo.label}
                  variant="outlined"
                  clickable
                  onClick={() => {
                    setEmail(demo.email);
                    setPassword(demo.pass);
                    setError(null);
                  }}
                />
              ))}
            </Stack>

            <Typography variant="body2" textAlign="center" sx={{ mt: 3 }}>
              New retail banking customer?{' '}
              <Link component={RouterLink} to="/register" underline="hover" fontWeight={600}>
                Create an account
              </Link>
            </Typography>
          </CardContent>
        </Card>
      </Container>
    </Box>
  );
};
