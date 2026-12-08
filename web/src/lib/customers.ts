import type { Customer, CustomerRef } from '../api/types';

/** "assoc of Bob Smith, Carol" for customers linked to others. */
export function assocHint(c: Pick<Customer, 'associations'>): string | null {
  return c.associations.length > 0 ? `assoc of ${c.associations.map((a) => a.displayName).join(', ')}` : null;
}

export function toRef(c: Pick<Customer, 'id' | 'displayName' | 'slug'>): CustomerRef {
  return { id: c.id, displayName: c.displayName, slug: c.slug };
}
