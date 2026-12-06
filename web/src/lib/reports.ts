export const GROUP_BY_OPTIONS = [
  { value: 'group', label: 'Item group' },
  { value: 'tags', label: 'Tag' },
];

/** "8 Mar 2026", or "1 Mar – 8 Mar 2026" for a range, from YYYY-MM-DD dates. */
export function periodLabel(start: string, end: string): string {
  const fmt = (d: string, opts: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat(undefined, { ...opts, timeZone: 'UTC' }).format(new Date(`${d}T00:00:00Z`));
  const full: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', year: 'numeric' };
  if (start === end) return fmt(start, full);
  const sameYear = start.slice(0, 4) === end.slice(0, 4);
  return `${fmt(start, sameYear ? { day: 'numeric', month: 'short' } : full)} – ${fmt(end, full)}`;
}
