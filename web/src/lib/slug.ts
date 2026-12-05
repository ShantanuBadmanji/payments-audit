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
