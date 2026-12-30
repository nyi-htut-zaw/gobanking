const CURRENCY_EXPONENTS: Record<string, number> = {
  USD: 2,
  EUR: 2,
  GBP: 2,
  CAD: 2,
  AUD: 2,
  SGD: 2,
  CHF: 2,
  JPY: 0,
  BHD: 3,
  KWD: 3,
};

const CURRENCY_SYMBOLS: Record<string, string> = {
  USD: '$',
  EUR: '€',
  GBP: '£',
  CAD: 'CA$',
  AUD: 'A$',
  SGD: 'S$',
  CHF: 'CHF ',
  JPY: '¥',
  BHD: 'BHD ',
  KWD: 'KWD ',
};

export const MAX_TRANSACTION_MINOR = 10_000_000_000_000;

export function getCurrencyExponent(currency = 'USD'): number {
  const norm = currency.trim().toUpperCase();
  return CURRENCY_EXPONENTS[norm] ?? 2;
}

/**
 * Parses an exact decimal string (e.g., "19.99") into integer minor units (1999)
 * using pure ASCII string and BigInt integer math — never IEEE-754 parseFloat!
 */
export function parseDecimalToMinor(raw: string, currency = 'USD'): number {
  const exp = getCurrencyExponent(currency);
  const trimmed = raw.trim();
  if (!trimmed) {
    throw new Error('Amount is required');
  }

  let s = trimmed;
  let negative = false;
  if (s.startsWith('-')) {
    negative = true;
    s = s.slice(1);
  } else if (s.startsWith('+')) {
    s = s.slice(1);
  }

  if (!s) {
    throw new Error('Invalid decimal amount');
  }

  const parts = s.split('.');
  if (parts.length > 2) {
    throw new Error('Invalid decimal format');
  }

  const wholePart = parts[0] === '' ? '0' : parts[0];
  const fracPart = parts.length === 2 ? parts[1] : '';

  if (parts.length === 2 && fracPart === '') {
    throw new Error('Trailing decimal point is not allowed');
  }
  if (!/^\d+$/.test(wholePart) || (fracPart !== '' && !/^\d+$/.test(fracPart))) {
    throw new Error('Amount must contain digits only');
  }
  if (fracPart.length > exp) {
    throw new Error(`${currency.toUpperCase()} supports at most ${exp} decimal places`);
  }

  const paddedFrac = fracPart.padEnd(exp, '0');
  const scale = BigInt(10 ** exp);
  const wholeBig = BigInt(wholePart);
  const fracBig = paddedFrac ? BigInt(paddedFrac) : 0n;
  const totalBig = wholeBig * scale + fracBig;

  if (totalBig > BigInt(Number.MAX_SAFE_INTEGER)) {
    throw new Error('Amount exceeds safe integer bounds');
  }

  const minor = Number(totalBig);
  return negative && minor !== 0 ? -minor : minor;
}

/**
 * Validates and parses a strictly positive transaction amount into integer minor units.
 */
export function parsePositiveTransactionMinor(raw: string, currency = 'USD'): number {
  const minor = parseDecimalToMinor(raw, currency);
  if (minor <= 0) {
    throw new Error('Transaction amount must be greater than zero');
  }
  if (minor > MAX_TRANSACTION_MINOR) {
    throw new Error('Transaction amount exceeds maximum allowed limit');
  }
  return minor;
}

/**
 * Formats integer minor units (e.g., 125075) into a human-readable currency string ("$1,250.75")
 * using exact BigInt integer division and remainder — never floating-point division.
 */
export function formatMinorToCurrency(minor: number, currency = 'USD'): string {
  if (!Number.isInteger(minor)) {
    throw new Error('Monetary minor units must be an integer');
  }
  const norm = currency.trim().toUpperCase();
  const exp = getCurrencyExponent(norm);
  const symbol = CURRENCY_SYMBOLS[norm] ?? `${norm} `;

  const negative = minor < 0;
  const absBig = BigInt(Math.abs(minor));
  const sign = negative ? '-' : '';

  if (exp === 0) {
    return `${sign}${symbol}${addThousandsSeparators(absBig.toString())}`;
  }

  const scale = BigInt(10 ** exp);
  const whole = absBig / scale;
  const frac = (absBig % scale).toString().padStart(exp, '0');

  return `${sign}${symbol}${addThousandsSeparators(whole.toString())}.${frac}`;
}

function addThousandsSeparators(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ',');
}

/**
 * Generates a collision-resistant UUIDv4 Idempotency-Key for safe transaction submission & retry.
 */
export function generateIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return 'idem-xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (ch) => {
    const r = (Math.random() * 16) | 0;
    const v = ch === 'x' ? r : (r & 0x3) | 0x8;
    return v.toString(16);
  });
}
