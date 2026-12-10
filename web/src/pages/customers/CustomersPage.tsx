import { ActionIcon, Anchor, Button, Center, Code, Loader, Stack, Table, Text, TextInput, VisuallyHidden } from '@mantine/core';
import { useDebouncedValue } from '@mantine/hooks';
import { SEARCH_DEBOUNCE_MS } from '../../lib/search';
import { IconPencil, IconPlus, IconSearch } from '@tabler/icons-react';
import { useState } from 'react';
import { useCustomerList } from '../../api/customers';
import type { Customer } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { LoadError } from '../../components/LoadError';
import { assocHint } from '../../lib/customers';
import { PageHeader } from '../../components/PageHeader';
import { TagList } from '../../components/TagList';
import { formatMoney } from '../../lib/money';
import { CreditModal } from './CreditModal';
import { CustomerFormModal } from './CustomerFormModal';

export default function CustomersPage() {
  const { can, profile } = useAuth();
  const currency = profile?.org?.currency ?? 'USD';
  const [crediting, setCrediting] = useState<Customer | null>(null);
  const [search, setSearch] = useState('');
  const [query] = useDebouncedValue(search.trim(), SEARCH_DEBOUNCE_MS);
  const list = useCustomerList(query);
  const [editing, setEditing] = useState<Customer | 'new' | null>(null);

  const rows = list.data?.pages.flatMap((p) => p.items) ?? [];
  const truncated = list.data?.pages.at(-1)?.truncated ?? false;
  const canEdit = can('customers:update');

  return (
    <Stack>
      <PageHeader
        title="Customers"
        actions={
          can('customers:create') && (
            <Button leftSection={<IconPlus size={18} />} onClick={() => setEditing('new')}>
              Add customer
            </Button>
          )
        }
      />
      <TextInput
        aria-label="Search customers"
        placeholder="Search by name"
        leftSection={<IconSearch size={16} />}
        rightSection={list.isFetching && !list.isFetchingNextPage ? <Loader size="xs" /> : null}
        value={search}
        onChange={(e) => setSearch(e.currentTarget.value)}
        maw={420}
      />

      {list.isError ? (
        <LoadError what="customers" onRetry={() => void list.refetch()} />
      ) : list.isPending ? (
        <Center py="xl">
          <Loader aria-label="Loading customers" />
        </Center>
      ) : rows.length === 0 ? (
        <Text c="dimmed" py="lg">
          {query ? `No customers match “${query}”.` : 'No customers yet.'}
        </Text>
      ) : (
        <Table.ScrollContainer minWidth={560}>
          <Table verticalSpacing="sm" highlightOnHover bg="var(--mantine-color-white)">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Name</Table.Th>
                <Table.Th>Slug</Table.Th>
                <Table.Th>Tags</Table.Th>
                <Table.Th ta="right">Credit</Table.Th>
                {canEdit && (
                  <Table.Th w={56}>
                    <VisuallyHidden>Actions</VisuallyHidden>
                  </Table.Th>
                )}
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((c) => (
                <Table.Tr key={c.id}>
                  <Table.Td>
                    <Text fw={500}>{c.displayName}</Text>
                    {assocHint(c) && (
                      <Text size="sm" c="dimmed">
                        {assocHint(c)}
                      </Text>
                    )}
                  </Table.Td>
                  <Table.Td>
                    <Code>{c.slug}</Code>
                  </Table.Td>
                  <Table.Td>
                    <TagList tags={c.tags} />
                  </Table.Td>
                  <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                    <Anchor component="button" type="button" size="sm" onClick={() => setCrediting(c)} aria-label={`Credit for ${c.displayName}`}>
                      {c.creditBalance > 0 ? formatMoney(c.creditBalance, currency) : 'None'}
                    </Anchor>
                  </Table.Td>
                  {canEdit && (
                    <Table.Td>
                      <ActionIcon variant="subtle" aria-label={`Edit ${c.displayName}`} onClick={() => setEditing(c)}>
                        <IconPencil size={18} />
                      </ActionIcon>
                    </Table.Td>
                  )}
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}

      {list.hasNextPage && (
        <Button variant="default" onClick={() => void list.fetchNextPage()} loading={list.isFetchingNextPage} mx="auto">
          Load more
        </Button>
      )}
      {truncated && (
        <Text size="sm" c="dimmed">
          Showing the first {rows.length} matches. Type more of the name to narrow the results.
        </Text>
      )}

      {crediting && <CreditModal customer={crediting} onClose={() => setCrediting(null)} />}
      {editing !== null && (
        <CustomerFormModal customer={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />
      )}
    </Stack>
  );
}
