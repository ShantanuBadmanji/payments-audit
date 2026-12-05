import { Button, Combobox, Group, Loader, Paper, Stack, Text, TextInput, useCombobox } from '@mantine/core';
import { useDebouncedValue } from '@mantine/hooks';
import { notifications } from '@mantine/notifications';
import { IconUserPlus } from '@tabler/icons-react';
import { useEffect, useRef, useState } from 'react';
import { isApiError } from '../api/client';
import { useCustomerSearch, useSaveCustomer } from '../api/customers';
import type { CustomerRef } from '../api/types';
import { assocHint, toRef } from '../lib/customers';
import { kebab } from '../lib/slug';

const ADD = '__add__';

interface CustomerSelectProps {
  value: CustomerRef | null;
  onChange: (c: CustomerRef | null) => void;
  /** Offer "Add “typed name”" when the user may create customers. */
  canCreate: boolean;
  autoFocus?: boolean;
}

/**
 * Single customer picker with server search and inline quick-add. Typing
 * "ali" lists "Alice Smith (assoc of Bob Smith)"; Enter picks the first match.
 */
export function CustomerSelect({ value, onChange, canCreate, autoFocus }: CustomerSelectProps) {
  const combobox = useCombobox({ onDropdownClose: () => combobox.resetSelectedOption() });
  const inputRef = useRef<HTMLInputElement>(null);
  const [search, setSearch] = useState('');
  const [q] = useDebouncedValue(search.trim(), 150);
  const results = useCustomerSearch(q);
  const create = useSaveCustomer();
  const matches = q ? (results.data?.items ?? []) : [];
  const typed = search.trim();

  // Keep the first option highlighted so Enter selects it.
  useEffect(() => {
    if (combobox.dropdownOpened) combobox.selectFirstOption();
  }, [results.data, combobox]);

  if (value) {
    return (
      <Paper withBorder p="sm" radius="md">
        <Group justify="space-between" wrap="nowrap">
          <Stack gap={0}>
            <Text size="xs" c="dimmed">
              Customer
            </Text>
            <Text fw={600}>{value.displayName}</Text>
          </Stack>
          <Button
            variant="default"
            size="xs"
            onClick={() => {
              onChange(null);
              setSearch('');
              requestAnimationFrame(() => inputRef.current?.focus());
            }}
          >
            Change
          </Button>
        </Group>
      </Paper>
    );
  }

  const quickAdd = () => {
    create.mutate(
      { input: { displayName: typed } },
      {
        onSuccess: (c) => {
          notifications.show({ color: 'teal', message: `Added customer ${c.displayName}` });
          onChange(toRef(c));
          setSearch('');
        },
        onError: (err) =>
          notifications.show({
            color: 'red',
            message: isApiError(err) ? err.message : "Couldn't add the customer. Please try again.",
          }),
      },
    );
  };

  return (
    <Combobox
      store={combobox}
      onOptionSubmit={(id) => {
        combobox.closeDropdown();
        if (id === ADD) return quickAdd();
        const c = matches.find((m) => m.id === id);
        if (c) {
          onChange(toRef(c));
          setSearch('');
        }
      }}
    >
      <Combobox.Target>
        <TextInput
          ref={inputRef}
          label="Customer"
          placeholder="Type a name"
          autoFocus={autoFocus}
          value={search}
          onChange={(e) => {
            setSearch(e.currentTarget.value);
            combobox.openDropdown();
          }}
          onFocus={() => combobox.openDropdown()}
          onBlur={() => combobox.closeDropdown()}
          rightSection={results.isFetching || create.isPending ? <Loader size="xs" /> : null}
        />
      </Combobox.Target>
      <Combobox.Dropdown hidden={!typed}>
        <Combobox.Options>
          {matches.map((c) => (
            <Combobox.Option value={c.id} key={c.id}>
              <Text size="sm">{c.displayName}</Text>
              {assocHint(c) && (
                <Text size="xs" c="dimmed">
                  {assocHint(c)}
                </Text>
              )}
            </Combobox.Option>
          ))}
          {matches.length === 0 && !results.isFetching && <Combobox.Empty>No matching customers</Combobox.Empty>}
          {canCreate && kebab(typed) && (
            <Combobox.Option value={ADD}>
              <Group gap="xs" wrap="nowrap">
                <IconUserPlus size={16} aria-hidden />
                <Text size="sm">Add “{typed}”</Text>
              </Group>
            </Combobox.Option>
          )}
        </Combobox.Options>
      </Combobox.Dropdown>
    </Combobox>
  );
}
