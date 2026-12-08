import type { GroupBy, GroupRow } from '../api/reports';

export const GROUP_BY_OPTIONS = [
  { value: 'item', label: 'Item' },
  { value: 'group', label: 'Item group' },
  { value: 'tags', label: 'Tag' },
];

/** Names a breakdown: its column heading and its total row. */
export function breakdownLabels(groupBy: GroupBy): { column: string; all: string } {
  switch (groupBy) {
    case 'tags':
      return { column: 'Tag', all: 'All lines' };
    case 'item':
      return { column: 'Item', all: 'All items' };
    default:
      return { column: 'Item group', all: 'All groups' };
  }
}

/** A breakdown row's name: an item's name, a group, a tag or "Untagged". */
export function rowName(row: GroupRow, groupBy: GroupBy): string {
  if (groupBy === 'item') return row.name || 'Unnamed item';
  return row.key === '' && groupBy === 'tags' ? 'Untagged' : row.key;
}

/** "8 Mar 2026", or "1 Mar – 8 Mar 2026" for a range, from YYYY-MM-DD dates. */
export function periodLabel(start: string, end: string): string {
  const fmt = (d: string, opts: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat(undefined, { ...opts, timeZone: 'UTC' }).format(new Date(`${d}T00:00:00Z`));
  const full: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', year: 'numeric' };
  if (start === end) return fmt(start, full);
  const sameYear = start.slice(0, 4) === end.slice(0, 4);
  return `${fmt(start, sameYear ? { day: 'numeric', month: 'short' } : full)} – ${fmt(end, full)}`;
}
