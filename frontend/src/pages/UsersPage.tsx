import React, { useCallback, useEffect, useState } from 'react';
import { PersonAdd as AddStaffIcon } from '@mui/icons-material';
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
import { useAuth } from '../context/AuthContext';
import type { Role, User } from '../types/banking';

export const UsersPage: React.FC = () => {
  const { user: currentUser } = useAuth();
  const [users, setUsers] = useState<User[]>([]);
  const [openCreate, setOpenCreate] = useState(false);
  const [fullName, setFullName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<Role>('TELLER');
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<string | null>(null);

  const loadUsers = useCallback(async () => {
    setError(null);
    try {
      const res = await bankingApi.listUsers({ page: 1, page_size: 50 });
      setUsers(res.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load users');
    }
  }, []);

  useEffect(() => {
    void loadUsers();
  }, [loadUsers]);

  const handleCreateStaff = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      const created = await bankingApi.createStaffUser({ email, password, full_name: fullName, role });
      setOpenCreate(false);
      setFullName('');
      setEmail('');
      setPassword('');
      setFeedback(`Provisioned ${created.role} account for ${created.email}`);
      await loadUsers();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create staff user');
    }
  };

  const toggleActive = async (target: User) => {
    setError(null);
    try {
      const updated = await bankingApi.updateUserStatus(target.id, !target.is_active);
      setFeedback(`User ${updated.email} is now ${updated.is_active ? 'ACTIVE' : 'DEACTIVATED'}`);
      await loadUsers();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update status');
    }
  };

  return (
    <Stack spacing={3}>
      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ sm: 'center' }} spacing={1.5}>
        <Box>
          <Typography variant="h5">Staff & User Access Control (RBAC)</Typography>
          <Typography variant="body2" color="text.secondary">
            Provision Teller/Admin credentials and revoke active access immediately
          </Typography>
        </Box>
        <Button variant="contained" startIcon={<AddStaffIcon />} onClick={() => setOpenCreate(true)}>
          Provision Staff Account
        </Button>
      </Stack>

      {error && <Alert severity="error">{error}</Alert>}
      {feedback && <Alert severity="success">{feedback}</Alert>}

      <Card>
        <CardContent>
          <Box sx={{ overflowX: 'auto' }}>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>Full Name</TableCell>
                  <TableCell>Email</TableCell>
                  <TableCell>Role</TableCell>
                  <TableCell>Status</TableCell>
                  <TableCell>Last Login</TableCell>
                  <TableCell align="right">Access Control</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {users.map((u) => (
                  <TableRow key={u.id} hover>
                    <TableCell sx={{ fontWeight: 600 }}>{u.full_name}</TableCell>
                    <TableCell>{u.email}</TableCell>
                    <TableCell>
                      <Chip
                        size="small"
                        label={u.role}
                        color={u.role === 'ADMIN' ? 'error' : u.role === 'TELLER' ? 'warning' : 'success'}
                      />
                    </TableCell>
                    <TableCell>
                      <Chip
                        size="small"
                        label={u.is_active ? 'ACTIVE' : 'DEACTIVATED'}
                        color={u.is_active ? 'success' : 'default'}
                        variant="outlined"
                      />
                    </TableCell>
                    <TableCell>{u.last_login_at ? new Date(u.last_login_at).toLocaleString() : 'Never'}</TableCell>
                    <TableCell align="right">
                      {u.id !== currentUser?.id && (
                        <Button
                          size="small"
                          color={u.is_active ? 'error' : 'success'}
                          onClick={() => void toggleActive(u)}
                        >
                          {u.is_active ? 'Deactivate' : 'Activate'}
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Box>
        </CardContent>
      </Card>

      <Dialog open={openCreate} onClose={() => setOpenCreate(false)} maxWidth="xs" fullWidth>
        <DialogTitle>Provision Staff User</DialogTitle>
        <Box component="form" onSubmit={handleCreateStaff}>
          <DialogContent>
            <Stack spacing={2} sx={{ mt: 0.5 }}>
              <TextField label="Full Name" required fullWidth value={fullName} onChange={(e) => setFullName(e.target.value)} />
              <TextField label="Email" type="email" required fullWidth value={email} onChange={(e) => setEmail(e.target.value)} />
              <TextField
                label="Initial Password (min 8 chars)"
                type="password"
                required
                fullWidth
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
              <FormControl fullWidth>
                <InputLabel>RBAC Role</InputLabel>
                <Select label="RBAC Role" value={role} onChange={(e) => setRole(e.target.value as Role)}>
                  <MenuItem value="TELLER">TELLER</MenuItem>
                  <MenuItem value="ADMIN">ADMIN</MenuItem>
                </Select>
              </FormControl>
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setOpenCreate(false)}>Cancel</Button>
            <Button type="submit" variant="contained">Create Staff User</Button>
          </DialogActions>
        </Box>
      </Dialog>
    </Stack>
  );
};
