import { describe, expect, it } from 'vitest';
import { addDays, formatAge, formatWhen, todayIn } from './dates';

describe('dates', () => {
  it('computes today in the org timezone, not the browser one', () => {
    const instant = new Date('2026-03-08T04:30:00Z'); // 23:30 on Mar 7 in New York
    expect(todayIn('America/New_York', instant)).toBe('2026-03-07');
    expect(todayIn('Asia/Kolkata', instant)).toBe('2026-03-08');
  });

  it('adds calendar days across month and year ends', () => {
    expect(addDays('2026-03-01', -1)).toBe('2026-02-28');
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01');
    expect(addDays('2026-03-08', -6)).toBe('2026-03-02');
  });

  it('shows a time for today and a date with time otherwise, in the org timezone', () => {
    const now = new Date('2026-03-08T10:00:00Z'); // 15:30 on Mar 8 in Kolkata
    expect(formatWhen('2026-03-08T04:30:00Z', 'Asia/Kolkata', now)).toMatch(/^10:00/);
    expect(formatWhen('2026-03-07T04:30:00Z', 'Asia/Kolkata', now)).toMatch(/Mar 7|7 Mar/);
  });

  it('describes ages in rough units', () => {
    const now = Date.parse('2026-03-08T10:00:00Z');
    expect(formatAge('2026-03-08T09:59:30Z', now)).toBe('just now');
    expect(formatAge('2026-03-08T09:48:00Z', now)).toBe('12 min ago');
    expect(formatAge('2026-03-08T06:30:00Z', now)).toBe('3 h ago');
    expect(formatAge('2026-03-06T09:00:00Z', now)).toBe('2 d ago');
  });
});
