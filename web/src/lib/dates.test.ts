import { describe, expect, it } from 'vitest';
import { addDays, todayIn } from './dates';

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
});
