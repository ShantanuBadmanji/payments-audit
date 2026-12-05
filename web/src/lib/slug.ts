// Mirrors server/internal/utils.Kebab so forms can preview what the server
// will store. The server stays the source of truth.

/** "  Café  Crème! " -> "cafe-creme" */
export function kebab(s: string): string {
  return s
    .normalize('NFKD')
    .replace(/\p{Mn}/gu, '')
    .normalize('NFC')
    .toLowerCase()
    .replace(/[^\p{L}\p{Nd}]+/gu, '-')
    .replace(/^-+|-+$/g, '');
}

/** Kebab-cases tags, dropping empties and duplicates (first one wins). */
export function normalizeTags(tags: string[]): string[] {
  return [...new Set(tags.map(kebab).filter(Boolean))];
}

/**
 * Client-side twin of the server's search: every word of the query must
 * start a word of one of the fields ("ice lat" matches "iced-latte").
 */
export function matchesWords(queryText: string, fields: string[]): boolean {
  const tokens = kebab(queryText).split('-').filter(Boolean);
  if (tokens.length === 0) return true;
  const words = fields.flatMap((f) => kebab(f).split('-'));
  return tokens.every((t) => words.some((w) => w.startsWith(t)));
}
