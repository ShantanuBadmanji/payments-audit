import { describe, expect, it } from 'vitest';
import { kebab, normalizeTags } from './slug';

describe('kebab', () => {
  // Same cases as the server's TestKebab.
  it.each([
    ['Alice Smith', 'alice-smith'],
    ['  To-Go  Box! ', 'to-go-box'],
    ['Café Crème', 'cafe-creme'],
    ['COLD_drinks', 'cold-drinks'],
    ['--already-kebab--', 'already-kebab'],
    ['Item #1 (large)', 'item-1-large'],
    ['', ''],
    ['!!!', ''],
    ['Ünïcödé Nàmé', 'unicode-name'],
    ['multi   space\ttabs', 'multi-space-tabs'],
  ])('%j -> %j', (input, want) => {
    expect(kebab(input)).toBe(want);
  });
});

describe('normalizeTags', () => {
  it('kebab-cases, drops empties and de-duplicates', () => {
    expect(normalizeTags(['VIP', 'vip ', '', '!!', 'Regular Customer'])).toEqual(['vip', 'regular-customer']);
  });
});
