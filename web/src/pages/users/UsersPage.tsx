import {
  ActionIcon,
  Badge,
  Button,
  Center,
  Group,
  Loader,
  Menu,
  SegmentedControl,
  Stack,
  Table,
  Text,
  TextInput,
  VisuallyHidden,
} from '@mantine/core';
import { IconDots, IconKey, IconPencil, IconPlus, IconSearch, IconUserCheck, IconUserOff } from '@tabler/icons-react';
import { useState } from 'react';
import { useRoles, useUsers, type UserView } from '../../api/admin';
import { useAuth } from '../../auth/useAuth';
import { GuardedActionIcon } from '../../components/GuardedActionIcon';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { ToneBadge } from '../../components/StatusBadge';
import { accessBlocker } from '../../lib/permissions';
import { AccessModal, ResetPasswordModal, UserFormModal } from './UserModals';

type StatusFilter = 'all' | 'active' | 'disabled';

export default function UsersPage() {
  const { can, profile } = useAuth();
  const users = useUsers();
  const roles = useRoles();
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState<StatusFilter>('active');
  const [editing, setEditing] = useState<UserView | 'new' | null>(null);
  const [resetting, setResetting] = useState<UserView | null>(null);
  const [toggling, setToggling] = useState<UserView | null>(null);
  const manage = can('users:manage');
  const meId = profile?.user.id ?? '';
  const roleList = roles.data?.items ?? [];
  const roleName = new Map(roleList.map((r) => [r.id, r.name]));

  const all = users.data?.items ?? [];
  const q = search.trim().toLowerCase();
  const rows = all.filter(
    (u) =>
      (status === 'all' || u.disabled === (status === 'disabled')) &&
      (!q || u.displayName.toLowerCase().includes(q) || u.email.includes(q)),
  );
  const disabledCount = all.filter((u) => u.disabled).length;

  return (
    <Stack>
      <PageHeader
        title="Users"
        actions={
          manage && (
            <Button leftSection={<IconPlus size={18} />} onClick={() => setEditing('new')} disabled={!roles.data}>
              Add user
            </Button>
          )
        }
      />
      <Group gap="sm" align="flex-end">
        <TextInput
          aria-label="Search users"
          placeholder="Search by name or email"
          leftSection={<IconSearch size={16} />}
          value={search}
          onChange={(e) => setSearch(e.currentTarget.value)}
          w={{ base: '100%', xs: 320 }}
        />
        <SegmentedControl
          aria-label="Show users"
          value={status}
          onChange={(v) => setStatus(v as StatusFilter)}
          data={[
            { value: 'active', label: 'Active' },
            { value: 'disabled', label: `Disabled${disabledCount ? ` (${disabledCount})` : ''}` },
            { value: 'all', label: 'All' },
          ]}
        />
      </Group>

      {users.isError ? (
        <LoadError what="users" onRetry={() => void users.refetch()} />
      ) : users.isPending ? (
        <Center py="xl">
          <Loader aria-label="Loading users" />
        </Center>
      ) : rows.length === 0 ? (
        <Text c="dimmed" py="lg">
          {q ? 'No users match this search.' : status === 'disabled' ? 'No disabled users.' : 'No users.'}
        </Text>
      ) : (
        <Table.ScrollContainer minWidth={640}>
          <Table verticalSpacing="sm" highlightOnHover bg="var(--mantine-color-white)">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Name</Table.Th>
                <Table.Th>Email</Table.Th>
                <Table.Th>Roles</Table.Th>
                <Table.Th>Status</Table.Th>
                {manage && (
                  <Table.Th w={96}>
                    <VisuallyHidden>Actions</VisuallyHidden>
                  </Table.Th>
                )}
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((u) => {
                const self = u.id === meId;
                const blocker = accessBlocker(u, meId, roleList, can);
                // Others' details follow the same guard as their access.
                const editBlocker = self || u.isOwner ? null : blocker;
                return (
                  <Table.Tr key={u.id} c={u.disabled ? 'dimmed' : undefined}>
                    <Table.Td>
                      <Group gap="xs" wrap="nowrap">
                        <Text fw={500} size="sm">
                          {u.displayName}
                        </Text>
                        {u.isOwner && <ToneBadge tone="info">Owner</ToneBadge>}
                        {self && <ToneBadge tone="neutral">You</ToneBadge>}
                      </Group>
                    </Table.Td>
                    <Table.Td>
                      <Text size="sm">{u.email}</Text>
                    </Table.Td>
                    <Table.Td>
                      <Group gap={4}>
                        {u.roleIds.length === 0 ? (
                          <Text size="sm" c="dimmed">
                            None
                          </Text>
                        ) : (
                          u.roleIds.map((id) => (
                            <Badge key={id} variant="outline" color="pamsSlate" tt="none">
                              {roleName.get(id) ?? 'Unknown role'}
                            </Badge>
                          ))
                        )}
                      </Group>
                    </Table.Td>
                    <Table.Td>
                      {u.disabled ? <ToneBadge tone="neutral">Disabled</ToneBadge> : <ToneBadge tone="positive">Active</ToneBadge>}
                    </Table.Td>
                    {manage && (
                      <Table.Td>
                        <Group gap={4} justify="flex-end" wrap="nowrap">
                          <GuardedActionIcon
                            variant="subtle"
                            aria-label={`Edit ${u.displayName}`}
                            blocker={editBlocker}
                            onClick={() => setEditing(u)}
                            disabled={!roles.data}
                          >
                            <IconPencil size={18} />
                          </GuardedActionIcon>
                          {!self && !u.isOwner && blocker && (
                            <GuardedActionIcon variant="subtle" aria-label={`More actions for ${u.displayName}`} blocker={blocker} onClick={() => {}}>
                              <IconDots size={18} />
                            </GuardedActionIcon>
                          )}
                          {!self && !u.isOwner && !blocker && (
                            <Menu position="bottom-end" withinPortal>
                              <Menu.Target>
                                <ActionIcon variant="subtle" aria-label={`More actions for ${u.displayName}`}>
                                  <IconDots size={18} />
                                </ActionIcon>
                              </Menu.Target>
                              <Menu.Dropdown>
                                <Menu.Item leftSection={<IconKey size={16} aria-hidden />} onClick={() => setResetting(u)}>
                                  Reset password
                                </Menu.Item>
                                {u.disabled ? (
                                  <Menu.Item leftSection={<IconUserCheck size={16} aria-hidden />} onClick={() => setToggling(u)}>
                                    Enable
                                  </Menu.Item>
                                ) : (
                                  <Menu.Item
                                    color="red.9"
                                    leftSection={<IconUserOff size={16} aria-hidden />}
                                    onClick={() => setToggling(u)}
                                  >
                                    Disable
                                  </Menu.Item>
                                )}
                              </Menu.Dropdown>
                            </Menu>
                          )}
                        </Group>
                      </Table.Td>
                    )}
                  </Table.Tr>
                );
              })}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      {users.data?.truncated && (
        <Text size="sm" c="dimmed">
          Showing the first {all.length} users.
        </Text>
      )}

      {editing !== null && (
        <UserFormModal user={editing === 'new' ? null : editing} roles={roleList} onClose={() => setEditing(null)} />
      )}
      {resetting && <ResetPasswordModal user={resetting} onClose={() => setResetting(null)} />}
      {toggling && <AccessModal user={toggling} onClose={() => setToggling(null)} />}
    </Stack>
  );
}
