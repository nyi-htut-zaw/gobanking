import { describe, expect, it } from 'vitest';
import {
  formatMinorToCurrency,
  generateIdempotencyKey,
  parseDecimalToMinor,
  parsePositiveTransactionMinor,
} from './money';

describe('Minor-Unit Zero-Float Money Utilities', () => {
  it('avoids IEEE-754 floating-point precision drift (19.99 and 0.10 + 0.20)', () => {
    // In JS float math: 19.99 * 100 === 1998.9999999999998
    expect(parseDecimalToMinor('19.99', 'USD')).toBe(1999);

    const sum = parseDecimalToMinor('0.10', 'USD') + parseDecimalToMinor('0.20', 'USD');
    expect(sum).toBe(30);
    expect(formatMinorToCurrency(sum, 'USD')).toBe('$0.30');
  });

  it('parses and formats multi-currency scales accurately', () => {
    expect(parseDecimalToMinor('1250.5', 'USD')).toBe(125050);
    expect(formatMinorToCurrency(125050, 'USD')).toBe('$1,250.50');
    expect(formatMinorToCurrency(-4505, 'USD')).toBe('-$45.05');
    expect(parseDecimalToMinor('15000', 'JPY')).toBe(15000);
    expect(formatMinorToCurrency(15000, 'JPY')).toBe('¥15,000');
    expect(parseDecimalToMinor('12.345', 'KWD')).toBe(12345);
    expect(formatMinorToCurrency(12345, 'KWD')).toBe('KWD 12.345');
  });

  it('rejects excess fractional precision, scientific notation, and non-positive transactions', () => {
    expect(() => parseDecimalToMinor('10.555', 'USD')).toThrow(/at most 2 decimal places/);
    expect(() => parseDecimalToMinor('1e4', 'USD')).toThrow();
    expect(() => parsePositiveTransactionMinor('0.00', 'USD')).toThrow(/greater than zero/);
    expect(() => parsePositiveTransactionMinor('-10.00', 'USD')).toThrow(/greater than zero/);
  });

  it('generates distinct non-empty idempotency keys', () => {
    const k1 = generateIdempotencyKey();
    const k2 = generateIdempotencyKey();
    expect(k1.length).toBeGreaterThanOrEqual(32);
    expect(k1).not.toBe(k2);
  });
});
