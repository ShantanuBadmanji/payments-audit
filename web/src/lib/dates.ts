// Calendar dates are "YYYY-MM-DD" strings in the org's timezone, which is
// what the API expects; times are shown in the org's timezone too, so every
// device at a branch agrees on what "today" means.

/** Today's date in timeZone, e.g. "2026-03-08". */
export function todayIn(timeZone: string, now: Date = new Date()): string {
  // en-CA formats dates as YYYY-MM-DD.
  return new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now);
}

/** Calendar arithmetic on YYYY-MM-DD strings (timezone-free). */
export function addDays(date: string, days: number): string {
  const [y, m, d] = date.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d + days)).toISOString().slice(0, 10);
}

export function formatDateTime(iso: string, timeZone: string): string {
  return new Intl.DateTimeFormat(undefined, { timeZone, dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso));
}

export function formatTime(iso: string, timeZone: string): string {
  return new Intl.DateTimeFormat(undefined, { timeZone, timeStyle: 'short' }).format(new Date(iso));
}

/** "14:02" for today in timeZone, otherwise "5 Dec, 14:02". */
export function formatWhen(iso: string, timeZone: string, now: Date = new Date()): string {
  const at = new Date(iso);
  if (todayIn(timeZone, at) === todayIn(timeZone, now)) return formatTime(iso, timeZone);
  return new Intl.DateTimeFormat(undefined, {
    timeZone,
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  }).format(at);
}

/** How long ago iso was: "just now", "12 min ago", "3 h ago", "2 d ago". */
export function formatAge(iso: string, now: number = Date.now()): string {
  const min = Math.floor((now - Date.parse(iso)) / 60_000);
  if (min < 1) return 'just now';
  if (min < 60) return `${min} min ago`;
  if (min < 24 * 60) return `${Math.floor(min / 60)} h ago`;
  return `${Math.floor(min / (24 * 60))} d ago`;
}
