import { MultiSelect, Stack, Text, type ComboboxItem, type OptionsFilter } from '@mantine/core';
import { useDebouncedValue } from '@mantine/hooks';
import { useMemo, useState, type ReactNode } from 'react';
import { useCustomerSearch } from '../../api/customers';
import type { CustomerRef } from '../../api/types';
import { SEARCH_DEBOUNCE_MS } from '../../lib/search';

// The server already filtered the options by the search text.
const serverFiltered: OptionsFilter = ({ options }) => options;

interface CustomerPickerProps {
  label: string;
  description?: ReactNode;
  value: CustomerRef[];
  onChange: (refs: CustomerRef[]) => void;
  /** The customer being edited, who can't be associated with itself. */
  excludeId?: string;
  error?: ReactNode;
  max?: number;
}

/** Multi-select of customers backed by server-side search. */
export function CustomerPicker({ label, description, value, onChange, excludeId, error, max = 10 }: CustomerPickerProps) {
  const [search, setSearch] = useState('');
  const [q] = useDebouncedValue(search.trim(), SEARCH_DEBOUNCE_MS);
  const results = useCustomerSearch(q);

  // Every customer seen so far, so selected ids keep their labels and slugs.
  const known = useMemo(() => {
    const m = new Map<string, CustomerRef>(value.map((r) => [r.id, r]));
    for (const c of results.data?.items ?? []) m.set(c.id, { id: c.id, displayName: c.displayName, slug: c.slug });
    return m;
  }, [value, results.data]);

  const data = useMemo(() => {
    const seen = new Set<string>();
    const out: ComboboxItem[] = [];
    const add = (r: CustomerRef) => {
      if (r.id === excludeId || seen.has(r.id)) return;
      seen.add(r.id);
      out.push({ value: r.id, label: r.displayName });
    };
    value.forEach(add);
    if (q) results.data?.items.forEach(add);
    return out;
  }, [value, results.data, q, excludeId]);

  return (
    <MultiSelect
      label={label}
      description={description}
      error={error}
      placeholder={value.length < max ? 'Search customers' : undefined}
      data={data}
      value={value.map((r) => r.id)}
      onChange={(ids) => onChange(ids.flatMap((id) => known.get(id) ?? []))}
      searchable
      searchValue={search}
      onSearchChange={setSearch}
      filter={serverFiltered}
      maxValues={max}
      hidePickedOptions
      nothingFoundMessage={q ? (results.isFetching ? 'Searching…' : 'No matching customers') : 'Type a name to search'}
      renderOption={({ option }) => (
        <Stack gap={0}>
          <Text size="sm">{option.label}</Text>
          <Text size="xs" c="dimmed">
            {known.get(option.value)?.slug}
          </Text>
        </Stack>
      )}
    />
  );
}
