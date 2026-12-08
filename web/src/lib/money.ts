// Money is stored as integers in the currency's minor unit (cents for USD,
// whole yen for JPY, fils for KWD). These helpers convert at the UI edge
// without floating-point arithmetic on stored values.

const digitsCache = new Map<string, number>();

/** Decimal places of the currency's minor unit: USD 2, JPY 0, KWD 3. */
export function minorUnits(currency: string): number {
  let d = digitsCache.get(currency);
  if (d === undefined) {
    d = new Intl.NumberFormat('en', { style: 'currency', currency }).resolvedOptions().maximumFractionDigits ?? 2;
    digitsCache.set(currency, d);
  }
  return d;
}

/** Formats an integer minor-unit amount, e.g. (300, 'USD') -> "$3.00". */
export function formatMoney(minor: number, currency: string, locale?: string): string {
  const digits = minorUnits(currency);
  return new Intl.NumberFormat(locale, {
    style: 'currency',
    currency,
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(minor / 10 ** digits);
}

/**
 * Parses a user-typed major-unit amount ("3", "3.5", "1,234.50") into minor
 * units using string arithmetic. Returns null for invalid input or more
 * decimals than the currency allows.
 */
export function toMinor(input: string, currency: string): number | null {
  const digits = minorUnits(currency);
  const s = input.trim().replace(/,/g, '');
  const m = /^(\d+)(?:\.(\d*))?$/.exec(s);
  if (!m) return null;
  const whole = m[1];
  const frac = m[2] ?? '';
  if (frac.length > digits) return null;
  const value = Number(whole + frac.padEnd(digits, '0'));
  return Number.isSafeInteger(value) ? value : null;
}

/** Formats minor units as a plain major-unit string for inputs: (350, 'USD') -> "3.50". */
export function fromMinor(minor: number, currency: string): string {
  const digits = minorUnits(currency);
  if (digits === 0) return String(minor);
  const sign = minor < 0 ? '-' : '';
  const abs = String(Math.abs(minor)).padStart(digits + 1, '0');
  return `${sign}${abs.slice(0, -digits)}.${abs.slice(-digits)}`;
}

/** The currency's symbol in the user's locale, e.g. "$" or "₹". */
export function currencySymbol(currency: string, locale?: string): string {
  const part = new Intl.NumberFormat(locale, { style: 'currency', currency })
    .formatToParts(0)
    .find((p) => p.type === 'currency');
  return part?.value ?? currency;
}

/** Minor units as a number in the main unit, for charts: (1250, 'USD') -> 12.5. */
export function toMajor(minor: number, currency: string): number {
  return minor / 10 ** minorUnits(currency);
}

/** A main-unit amount, compact for axes and bar ends: 1250 -> "$1.3K". */
export function formatMajorCompact(major: number, currency: string, locale?: string): string {
  return new Intl.NumberFormat(locale, {
    style: 'currency',
    currency,
    notation: 'compact',
    maximumFractionDigits: major !== 0 && Math.abs(major) < 10 ? minorUnits(currency) : 1,
  }).format(major);
}

/** A main-unit amount in full, for tooltips: 12.5 -> "$12.50". */
export function formatMajor(major: number, currency: string, locale?: string): string {
  const digits = minorUnits(currency);
  return new Intl.NumberFormat(locale, {
    style: 'currency',
    currency,
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(major);
}

export function formatCount(n: number, locale?: string): string {
  return new Intl.NumberFormat(locale).format(n);
}
