import { createTheme } from '@mui/material/styles';

export const bankingTheme = createTheme({
  palette: {
    mode: 'light',
    primary: {
      main: '#0B2545',
      light: '#134074',
      dark: '#061529',
    },
    secondary: {
      main: '#0E7C66',
      light: '#14A387',
      dark: '#095243',
    },
    background: {
      default: '#F4F7FA',
      paper: '#FFFFFF',
    },
    success: {
      main: '#0E7C66',
    },
    warning: {
      main: '#D97706',
    },
    error: {
      main: '#C53030',
    },
  },
  typography: {
    fontFamily: '"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
    h4: { fontWeight: 700, letterSpacing: '-0.02em' },
    h5: { fontWeight: 700, letterSpacing: '-0.015em' },
    h6: { fontWeight: 600 },
    subtitle1: { fontWeight: 600 },
  },
  shape: {
    borderRadius: 10,
  },
  components: {
    MuiButton: {
      styleOverrides: {
        root: {
          textTransform: 'none',
          fontWeight: 600,
          borderRadius: 8,
        },
      },
    },
    MuiCard: {
      styleOverrides: {
        root: {
          boxShadow: '0 1px 3px rgba(11, 37, 69, 0.08), 0 1px 2px rgba(11, 37, 69, 0.04)',
          border: '1px solid #E2E8F0',
        },
      },
    },
    MuiTableCell: {
      styleOverrides: {
        head: {
          fontWeight: 600,
          backgroundColor: '#F8FAFC',
          color: '#334155',
        },
      },
    },
  },
});
