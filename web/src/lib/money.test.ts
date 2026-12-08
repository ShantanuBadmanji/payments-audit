import { describe, expect, it } from 'vitest';
import { formatMoney, fromMinor, minorUnits, toMinor } from './money';

describe('money', () => {
  it('knows minor units per currency', () => {
    expect(minorUnits('USD')).toBe(2);
    expect(minorUnits('INR')).toBe(2);
    expect(minorUnits('JPY')).toBe(0);
    expect(minorUnits('KWD')).toBe(3);
  });

  it('formats minor units', () => {
    expect(formatMoney(300, 'USD', 'en-US')).toBe('$3.00');
    expect(formatMoney(123456, 'USD', 'en-US')).toBe('$1,234.56');
    expect(formatMoney(500, 'JPY', 'en-US')).toBe('¥500');
    expect(formatMoney(1500, 'KWD', 'en-US')).toMatch(/1\.500/);
  });

  it('parses typed amounts without float error', () => {
    expect(toMinor('3', 'USD')).toBe(300);
    expect(toMinor('3.5', 'USD')).toBe(350);
    expect(toMinor('0.29', 'USD')).toBe(29); // 0.29 * 100 = 28.999... in floats
    expect(toMinor('1,234.50', 'USD')).toBe(123450);
    expect(toMinor('500', 'JPY')).toBe(500);
    expect(toMinor('1.234', 'KWD')).toBe(1234);
  });

  it('rejects invalid amounts', () => {
    for (const bad of ['', 'abc', '-1', '1.234', '1.2.3', '1e3']) {
      expect(toMinor(bad, 'USD'), bad).toBeNull();
    }
    expect(toMinor('1.5', 'JPY')).toBeNull();
  });

  it('round-trips for inputs', () => {
    expect(fromMinor(350, 'USD')).toBe('3.50');
    expect(fromMinor(5, 'USD')).toBe('0.05');
    expect(fromMinor(500, 'JPY')).toBe('500');
    expect(toMinor(fromMinor(1234, 'KWD'), 'KWD')).toBe(1234);
  });
});
