import {
  ActionIcon,
  Alert,
  Button,
  Center,
  Group,
  Loader,
  Menu,
  Modal,
  SegmentedControl,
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
import { IconAlertCircle, IconCrown, IconDots, IconPlayerPause, IconPlayerPlay, IconSearch } from '@tabler/icons-react';
import { useState } from 'react';
import { isApiError } from '../../api/client';
import { useOrgs, useOrgUsers, usePlatformTransfer, useSetOrgStatus, type OrgFilter, type OrgSummary } from '../../api/admin';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { ToneBadge } from '../../components/StatusBadge';

const dateOnly = (iso: string) => new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' }).format(new Date(iso));

export default function PlatformPage() {
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState<OrgFilter['status']>('');
  const [q] = useDebouncedValue(search.trim(), SEARCH_DEBOUNCE_MS);
  const orgs = useOrgs({ search: q, status });
  const [statusFor, setStatusFor] = useState<OrgSummary | null>(null);
  const [transferFor, setTransferFor] = useState<OrgSummary | null>(null);
  const rows = orgs.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    <Stack>
      <PageHeader title="Organizations" />
      <Group gap="sm" align="flex-end">
        <TextInput
          aria-label="Search organizations"
          placeholder="Search by name"
          leftSection={<IconSearch size={16} />}
          rightSection={orgs.isFetching && !orgs.isFetchingNextPage ? <Loader size="xs" /> : null}
          value={search}
          onChange={(e) => setSearch(e.currentTarget.value)}
          w={{ base: '100%', xs: 320 }}
        />
        <SegmentedControl
          aria-label="Show organizations"
          value={status}
          onChange={(v) => setStatus(v as OrgFilter['status'])}
          data={[
            { value: '', label: 'All' },
            { value: 'active', label: 'Active' },
            { value: 'suspended', label: 'Suspended' },
          ]}
        />
      </Group>

      {orgs.isError ? (
        <LoadError what="organizations" onRetry={() => void orgs.refetch()} />
      ) : orgs.isPending ? (
        <Center py="xl">
          <Loader aria-label="Loading organizations" />
        </Center>
      ) : rows.length === 0 ? (
        <Text c="dimmed" py="lg">
          {q || status ? 'No organizations match these filters.' : 'No organizations yet.'}
        </Text>
      ) : (
        <Table.ScrollContainer minWidth={720}>
          <Table verticalSpacing="sm" highlightOnHover bg="var(--mantine-color-white)">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Organization</Table.Th>
                <Table.Th>Owner</Table.Th>
                <Table.Th ta="right">Users</Table.Th>
                <Table.Th>Status</Table.Th>
                <Table.Th>Created</Table.Th>
                <Table.Th w={56}>
                  <VisuallyHidden>Actions</VisuallyHidden>
                </Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((o) => (
                <Table.Tr key={o.id}>
                  <Table.Td>
                    <Text fw={500} size="sm">
                      {o.name}
                    </Text>
                    <Text size="xs" c="dimmed">
                      {o.currency} · {o.timezone}
                    </Text>
                  </Table.Td>
                  <Table.Td>
                    <Text size="sm">{o.ownerName || 'Unknown'}</Text>
                    <Text size="xs" c="dimmed">
                      {o.ownerEmail}
                    </Text>
                  </Table.Td>
                  <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                    {o.userCount}
                  </Table.Td>
                  <Table.Td>
                    {o.status === 'suspended' ? <ToneBadge tone="negative">Suspended</ToneBadge> : <ToneBadge tone="positive">Active</ToneBadge>}
                  </Table.Td>
                  <Table.Td>
                    <Text size="sm">{dateOnly(o.createdAt)}</Text>
                  </Table.Td>
                  <Table.Td>
                    <Menu position="bottom-end" withinPortal>
                      <Menu.Target>
                        <ActionIcon variant="subtle" aria-label={`Actions for ${o.name}`}>
                          <IconDots size={18} />
                        </ActionIcon>
                      </Menu.Target>
                      <Menu.Dropdown>
                        {o.status === 'suspended' ? (
                          <Menu.Item leftSection={<IconPlayerPlay size={16} aria-hidden />} onClick={() => setStatusFor(o)}>
                            Reactivate
                          </Menu.Item>
                        ) : (
                          <Menu.Item color="red.9" leftSection={<IconPlayerPause size={16} aria-hidden />} onClick={() => setStatusFor(o)}>
                            Suspend
                          </Menu.Item>
                        )}
                        <Menu.Item leftSection={<IconCrown size={16} aria-hidden />} onClick={() => setTransferFor(o)}>
                          Transfer ownership
                        </Menu.Item>
                      </Menu.Dropdown>
                    </Menu>
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      {orgs.hasNextPage && (
        <Button variant="default" onClick={() => void orgs.fetchNextPage()} loading={orgs.isFetchingNextPage} mx="auto">
          Load more
        </Button>
      )}

      {statusFor && <StatusModal org={statusFor} onClose={() => setStatusFor(null)} />}
      {transferFor && <PlatformTransferModal org={transferFor} onClose={() => setTransferFor(null)} />}
    </Stack>
  );
}

function StatusModal({ org, onClose }: { org: OrgSummary; onClose: () => void }) {
  const set = useSetOrgStatus();
  const suspending = org.status !== 'suspended';
  return (
    <Modal opened onClose={onClose} title={`${suspending ? 'Suspend' : 'Reactivate'} ${org.name}?`}>
      <Stack>
        <Text>
          {suspending
            ? `Its ${org.userCount} ${org.userCount === 1 ? 'user is' : 'users are'} blocked at once and can't sign in until you reactivate it. No data is deleted.`
            : 'Its users can sign in and work again.'}
        </Text>
        <Text size="sm" c="dimmed">
          The organization's activity log records this, with your name.
        </Text>
        {set.isError && (
          <Text c="var(--color-error-text)" size="sm" role="alert">
            {isApiError(set.error) ? set.error.message : "Couldn't save. Please try again."}
          </Text>
        )}
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose} data-autofocus>
            Cancel
          </Button>
          <Button
            color={suspending ? 'red.9' : undefined}
            loading={set.isPending}
            onClick={() =>
              set.mutate(
                { id: org.id, status: suspending ? 'suspended' : 'active' },
                {
                  onSuccess: () => {
                    notifications.show({ color: 'teal', message: `${suspending ? 'Suspended' : 'Reactivated'} ${org.name}` });
                    onClose();
                  },
                },
              )
            }
          >
            {suspending ? 'Suspend' : 'Reactivate'}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}

/** Recovery for an organization whose owner has lost access. */
function PlatformTransferModal({ org, onClose }: { org: OrgSummary; onClose: () => void }) {
  const users = useOrgUsers(org.id);
  const transfer = usePlatformTransfer();
  const [newOwnerId, setNewOwnerId] = useState<string | null>(null);
  const candidates = (users.data?.items ?? [])
    .filter((u) => !u.disabled && !u.isOwner)
    .map((u) => ({ value: u.id, label: `${u.displayName} (${u.email})` }));
  const fieldError = isApiError(transfer.error) ? transfer.error.fields.newOwnerId : undefined;

  return (
    <Modal opened onClose={onClose} title={`Transfer ownership of ${org.name}`}>
      <Stack>
        <Text size="sm">
          Use this when the owner ({org.ownerName || 'unknown'}) has lost access. The previous owner keeps the Admin role. The
          organization's activity log records the transfer, with your name.
        </Text>
        {transfer.isError && !fieldError && (
          <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
            {transfer.error.message}
          </Alert>
        )}
        <Select
          label="New owner"
          placeholder={users.isPending ? 'Loading users…' : 'Choose an active user'}
          data={candidates}
          value={newOwnerId}
          onChange={setNewOwnerId}
          searchable
          nothingFoundMessage="No other active users"
          error={fieldError}
          data-autofocus
        />
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>
            Cancel
          </Button>
          <Button
            color="red.9"
            disabled={!newOwnerId}
            loading={transfer.isPending}
            onClick={() =>
              newOwnerId &&
              transfer.mutate(
                { orgId: org.id, newOwnerId },
                {
                  onSuccess: () => {
                    notifications.show({ color: 'teal', message: `Ownership of ${org.name} transferred` });
                    onClose();
                  },
                },
              )
            }
          >
            Transfer ownership
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
