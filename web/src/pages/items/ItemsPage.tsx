import {
  ActionIcon,
  Badge,
  Button,
  Center,
  Group,
  Loader,
  Modal,
  Select,
  Stack,
  Table,
  Text,
  TextInput,
  VisuallyHidden,
} from '@mantine/core';
import { useDebouncedValue } from '@mantine/hooks';
import { SEARCH_DEBOUNCE_MS } from '../../lib/search';
import { notifications } from '@mantine/notifications';
import { IconPencil, IconPlus, IconSearch, IconTrash } from '@tabler/icons-react';
import { useState } from 'react';
import { useDeleteItem, useItemFacets, useItemList } from '../../api/items';
import type { Item } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { TagList } from '../../components/TagList';
import { formatMoney } from '../../lib/money';
import { ItemFormModal } from './ItemFormModal';

export default function ItemsPage() {
  const { can, profile } = useAuth();
  const currency = profile?.org?.currency ?? 'USD';
  const [search, setSearch] = useState('');
  const [group, setGroup] = useState<string | null>(null);
  const [query] = useDebouncedValue(search.trim(), SEARCH_DEBOUNCE_MS);
  const list = useItemList({ search: query, group: group ?? '' });
  const facets = useItemFacets();
  const [editing, setEditing] = useState<Item | 'new' | null>(null);
  const [deleting, setDeleting] = useState<Item | null>(null);

  const rows = list.data?.pages.flatMap((p) => p.items) ?? [];
  const canWrite = can('items:write');
  const canDelete = can('items:delete');
  const filtered = Boolean(query || group);

  return (
    <Stack>
      <PageHeader
        title="Items"
        actions={
          canWrite && (
            <Button leftSection={<IconPlus size={18} />} onClick={() => setEditing('new')}>
              Add item
            </Button>
          )
        }
      />
      <Group gap="sm" align="flex-end">
        <TextInput
          aria-label="Search items"
          placeholder="Search by name, group or tag"
          leftSection={<IconSearch size={16} />}
          rightSection={list.isFetching && !list.isFetchingNextPage ? <Loader size="xs" /> : null}
          value={search}
          onChange={(e) => setSearch(e.currentTarget.value)}
          w={{ base: '100%', xs: 320 }}
        />
        <Select
          aria-label="Filter by group"
          placeholder="All groups"
          data={facets.data?.groups.map((g) => ({ value: g.name, label: `${g.name} (${g.count})` })) ?? []}
          value={group}
          onChange={setGroup}
          clearable
          w={{ base: '100%', xs: 220 }}
        />
      </Group>

      {list.isError ? (
        <LoadError what="items" onRetry={() => void list.refetch()} />
      ) : list.isPending ? (
        <Center py="xl">
          <Loader aria-label="Loading items" />
        </Center>
      ) : rows.length === 0 ? (
        <Text c="dimmed" py="lg">
          {filtered ? 'No items match these filters.' : 'No items yet.'}
        </Text>
      ) : (
        <Table.ScrollContainer minWidth={600}>
          <Table verticalSpacing="sm" highlightOnHover bg="var(--mantine-color-white)">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Name</Table.Th>
                <Table.Th>Group</Table.Th>
                <Table.Th>Tags</Table.Th>
                <Table.Th ta="right">Price</Table.Th>
                {(canWrite || canDelete) && (
                  <Table.Th w={96}>
                    <VisuallyHidden>Actions</VisuallyHidden>
                  </Table.Th>
                )}
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((it) => (
                <Table.Tr key={it.id}>
                  <Table.Td fw={500}>{it.name}</Table.Td>
                  <Table.Td>
                    <Badge variant="outline" color="pamsSlate" tt="none">
                      {it.group}
                    </Badge>
                  </Table.Td>
                  <Table.Td>
                    <TagList tags={it.tags} />
                  </Table.Td>
                  <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                    {formatMoney(it.price, currency)}
                  </Table.Td>
                  {(canWrite || canDelete) && (
                    <Table.Td>
                      <Group gap={4} justify="flex-end" wrap="nowrap">
                        {canWrite && (
                          <ActionIcon variant="subtle" aria-label={`Edit ${it.name}`} onClick={() => setEditing(it)}>
                            <IconPencil size={18} />
                          </ActionIcon>
                        )}
                        {canDelete && (
                          <ActionIcon
                            variant="subtle"
                            color="red.9"
                            aria-label={`Delete ${it.name}`}
                            onClick={() => setDeleting(it)}
                          >
                            <IconTrash size={18} />
                          </ActionIcon>
                        )}
                      </Group>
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

      {editing !== null && (
        <ItemFormModal item={editing === 'new' ? null : editing} currency={currency} onClose={() => setEditing(null)} />
      )}
      {deleting && <DeleteItemModal item={deleting} onClose={() => setDeleting(null)} />}
    </Stack>
  );
}

function DeleteItemModal({ item, onClose }: { item: Item; onClose: () => void }) {
  const del = useDeleteItem();
  return (
    <Modal opened onClose={onClose} title="Delete item?">
      <Stack>
        <Text>
          Delete <strong>{item.name}</strong>? It will no longer be offered for sale. Past transactions keep their
          own copy of the item, so history and reports don't change.
        </Text>
        {del.isError && (
          <Text c="var(--color-error-text)" size="sm" role="alert">
            {del.error.message}
          </Text>
        )}
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose} data-autofocus>
            Cancel
          </Button>
          <Button
            color="red.9"
            loading={del.isPending}
            onClick={() =>
              del.mutate(item.id, {
                onSuccess: () => {
                  notifications.show({ color: 'teal', message: `Deleted ${item.name}` });
                  onClose();
                },
              })
            }
          >
            Delete
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
