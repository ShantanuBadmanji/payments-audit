// Option lists for currency and timezone pickers, from the runtime's Intl
// data so they match what the server (Go tz database, ISO 4217) accepts.

export interface Option {
  value: string;
  label: string;
}

const FALLBACK_CURRENCIES = ['USD', 'EUR', 'GBP', 'INR', 'JPY', 'AUD', 'CAD', 'SGD', 'AED'];
const FALLBACK_TIMEZONES = ['UTC', 'Asia/Kolkata', 'Europe/London', 'America/New_York', 'Asia/Singapore'];

function supported(key: 'currency' | 'timeZone', fallback: string[]): string[] {
  try {
    return Intl.supportedValuesOf(key);
  } catch {
    return fallback;
  }
}

export function currencyOptions(locale?: string): Option[] {
  const names = new Intl.DisplayNames(locale ? [locale] : undefined, { type: 'currency' });
  return supported('currency', FALLBACK_CURRENCIES).map((code) => ({
    value: code,
    label: `${code} — ${names.of(code) ?? code}`,
  }));
}

export function timezoneOptions(): Option[] {
  const zones = supported('timeZone', FALLBACK_TIMEZONES);
  if (!zones.includes('UTC')) zones.unshift('UTC');
  return zones.map((z) => ({ value: z, label: z.replace(/_/g, ' ') }));
}

export function browserTimezone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
}
