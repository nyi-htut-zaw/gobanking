import React, { useState } from 'react';
import {
  AccountBalance as BankIcon,
  AccountBalanceWallet as AccountsIcon,
  AdminPanelSettings as UsersIcon,
  Assessment as ReportsIcon,
  Dashboard as DashboardIcon,
  Description as SwaggerIcon,
  FactCheck as AuditIcon,
  Logout as LogoutIcon,
  Menu as MenuIcon,
  People as CustomersIcon,
  Person as ProfileIcon,
  SwapHoriz as TransactionsIcon,
} from '@mui/icons-material';
import {
  AppBar,
  Avatar,
  Box,
  Button,
  Chip,
  Divider,
  Drawer,
  IconButton,
  List,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  Stack,
  Toolbar,
  Typography,
} from '@mui/material';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { useAuth } from '../context/AuthContext';
import type { Role } from '../types/banking';

const DRAWER_WIDTH = 264;

interface NavItem {
  label: string;
  path: string;
  icon: React.ReactNode;
  roles: Role[];
}

const NAV_ITEMS: NavItem[] = [
  { label: 'Dashboard', path: '/', icon: <DashboardIcon />, roles: ['ADMIN', 'TELLER', 'CUSTOMER'] },
  { label: 'Bank Accounts', path: '/accounts', icon: <AccountsIcon />, roles: ['ADMIN', 'TELLER', 'CUSTOMER'] },
  { label: 'Transactions', path: '/transactions', icon: <TransactionsIcon />, roles: ['ADMIN', 'TELLER', 'CUSTOMER'] },
  { label: 'Statements & Reports', path: '/reports', icon: <ReportsIcon />, roles: ['ADMIN', 'TELLER', 'CUSTOMER'] },
  { label: 'My Profile', path: '/profile', icon: <ProfileIcon />, roles: ['CUSTOMER'] },
  { label: 'Customers & KYC', path: '/customers', icon: <CustomersIcon />, roles: ['ADMIN', 'TELLER'] },
  { label: 'Audit Trail', path: '/audit-logs', icon: <AuditIcon />, roles: ['ADMIN'] },
  { label: 'Staff & Users', path: '/users', icon: <UsersIcon />, roles: ['ADMIN'] },
];

export const AppLayout: React.FC = () => {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [mobileOpen, setMobileOpen] = useState(false);

  const visibleNav = NAV_ITEMS.filter((item) => user && item.roles.includes(user.role));

  const drawerContent = (
    <Box sx={{ height: '100%', display: 'flex', flexDirection: 'column', bgcolor: '#0B2545', color: '#FFFFFF' }}>
      <Stack direction="row" alignItems="center" spacing={1.5} sx={{ px: 2.5, py: 2.5 }}>
        <Avatar sx={{ bgcolor: '#0E7C66', width: 38, height: 38 }}>
          <BankIcon fontSize="small" />
        </Avatar>
        <Box>
          <Typography variant="subtitle1" sx={{ fontWeight: 700, lineHeight: 1.2, color: '#FFFFFF' }}>
            GoBanking Core
          </Typography>
          <Typography variant="caption" sx={{ color: 'rgba(255,255,255,0.68)' }}>
            ACID Ledger Platform
          </Typography>
        </Box>
      </Stack>

      <Divider sx={{ borderColor: 'rgba(255,255,255,0.12)' }} />

      <List sx={{ px: 1.5, py: 2, flexGrow: 1 }}>
        {visibleNav.map((item) => {
          const active = location.pathname === item.path;
          return (
            <ListItemButton
              key={item.path}
              onClick={() => {
                navigate(item.path);
                setMobileOpen(false);
              }}
              sx={{
                mb: 0.5,
                borderRadius: 2,
                bgcolor: active ? 'rgba(14, 124, 102, 0.28)' : 'transparent',
                borderLeft: active ? '3px solid #14A387' : '3px solid transparent',
                '&:hover': { bgcolor: 'rgba(255,255,255,0.08)' },
              }}
            >
              <ListItemIcon sx={{ color: active ? '#5EEAD4' : 'rgba(255,255,255,0.72)', minWidth: 38 }}>
                {item.icon}
              </ListItemIcon>
              <ListItemText
                primary={item.label}
                primaryTypographyProps={{
                  fontSize: '0.9rem',
                  fontWeight: active ? 600 : 500,
                  color: active ? '#FFFFFF' : 'rgba(255,255,255,0.85)',
                }}
              />
            </ListItemButton>
          );
        })}
      </List>

      <Divider sx={{ borderColor: 'rgba(255,255,255,0.12)' }} />

      <Box sx={{ p: 2 }}>
        <Button
          fullWidth
          variant="outlined"
          size="small"
          startIcon={<SwaggerIcon />}
          href="/swagger/index.html"
          target="_blank"
          rel="noopener noreferrer"
          sx={{
            color: 'rgba(255,255,255,0.88)',
            borderColor: 'rgba(255,255,255,0.24)',
            '&:hover': { borderColor: '#5EEAD4', bgcolor: 'rgba(255,255,255,0.06)' },
          }}
        >
          OpenAPI / Swagger Docs
        </Button>
      </Box>
    </Box>
  );

  return (
    <Box sx={{ display: 'flex', minHeight: '100vh', bgcolor: 'background.default' }}>
      <AppBar
        position="fixed"
        elevation={0}
        sx={{
          width: { md: `calc(100% - ${DRAWER_WIDTH}px)` },
          ml: { md: `${DRAWER_WIDTH}px` },
          bgcolor: '#FFFFFF',
          color: 'text.primary',
          borderBottom: '1px solid #E2E8F0',
        }}
      >
        <Toolbar sx={{ justifyContent: 'space-between' }}>
          <Stack direction="row" alignItems="center" spacing={1.5}>
            <IconButton
              color="inherit"
              edge="start"
              onClick={() => setMobileOpen(!mobileOpen)}
              sx={{ display: { md: 'none' } }}
            >
              <MenuIcon />
            </IconButton>
            <Typography variant="h6" sx={{ color: 'primary.main' }}>
              {visibleNav.find((n) => n.path === location.pathname)?.label ?? 'Banking Portal'}
            </Typography>
          </Stack>

          {user && (
            <Stack direction="row" alignItems="center" spacing={2}>
              <Box sx={{ textAlign: 'right', display: { xs: 'none', sm: 'block' } }}>
                <Typography variant="body2" sx={{ fontWeight: 600 }}>
                  {user.full_name}
                </Typography>
                <Typography variant="caption" color="text.secondary">
                  {user.email}
                </Typography>
              </Box>
              <Chip
                label={user.role}
                size="small"
                color={user.role === 'ADMIN' ? 'error' : user.role === 'TELLER' ? 'warning' : 'success'}
                sx={{ fontWeight: 700 }}
              />
              <Button
                variant="outlined"
                color="inherit"
                size="small"
                startIcon={<LogoutIcon />}
                onClick={() => {
                  logout();
                  navigate('/login');
                }}
              >
                Sign Out
              </Button>
            </Stack>
          )}
        </Toolbar>
      </AppBar>

      <Box component="nav" sx={{ width: { md: DRAWER_WIDTH }, flexShrink: { md: 0 } }}>
        <Drawer
          variant="temporary"
          open={mobileOpen}
          onClose={() => setMobileOpen(false)}
          ModalProps={{ keepMounted: true }}
          sx={{
            display: { xs: 'block', md: 'none' },
            '& .MuiDrawer-paper': { boxSizing: 'border-box', width: DRAWER_WIDTH },
          }}
        >
          {drawerContent}
        </Drawer>
        <Drawer
          variant="permanent"
          sx={{
            display: { xs: 'none', md: 'block' },
            '& .MuiDrawer-paper': { boxSizing: 'border-box', width: DRAWER_WIDTH, border: 'none' },
          }}
          open
        >
          {drawerContent}
        </Drawer>
      </Box>

      <Box
        component="main"
        sx={{
          flexGrow: 1,
          p: { xs: 2, sm: 3.5 },
          mt: 8,
          width: { md: `calc(100% - ${DRAWER_WIDTH}px)` },
          maxWidth: '100%',
        }}
      >
        <Outlet />
      </Box>
    </Box>
  );
};
