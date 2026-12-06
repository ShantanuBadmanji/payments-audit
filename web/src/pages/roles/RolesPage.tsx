import { ActionIcon, Button, Center, Group, Loader, Modal, Stack, Table, Text, VisuallyHidden } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconCopy, IconEye, IconPencil, IconPlus, IconTrash } from '@tabler/icons-react';
import { useState } from 'react';
import { isApiError } from '../../api/client';
import { useDeleteRole, useRoles, type Role } from '../../api/admin';
import { useAuth } from '../../auth/useAuth';
import { GuardedActionIcon } from '../../components/GuardedActionIcon';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { ToneBadge } from '../../components/StatusBadge';
import { missing } from '../../lib/permissions';
import { RoleFormModal, type RoleModalMode } from './RoleFormModal';

export default function RolesPage() {
  const { can } = useAuth();
  const roles = useRoles();
  const [modal, setModal] = useState<RoleModalMode | null>(null);
  const [deleting, setDeleting] = useState<Role | null>(null);
  const rows = roles.data?.items ?? [];

  return (
    <Stack>
      <PageHeader
        title="Roles"
        actions={
          <Button leftSection={<IconPlus size={18} />} onClick={() => setModal({ kind: 'new' })}>
            New role
          </Button>
        }
      />
      <Text c="dimmed" size="sm" maw={720}>
        A user can do what any of their roles allows. System roles are fixed; duplicate one to start a custom role, such as
        a cashier who may also correct past sales.
      </Text>

      {roles.isError ? (
        <LoadError what="roles" onRetry={() => void roles.refetch()} />
      ) : roles.isPending ? (
        <Center py="xl">
          <Loader aria-label="Loading roles" />
        </Center>
      ) : (
        <Table.ScrollContainer minWidth={640}>
          <Table verticalSpacing="sm" highlightOnHover bg="var(--mantine-color-white)">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Role</Table.Th>
                <Table.Th ta="right">Permissions</Table.Th>
                <Table.Th ta="right">Users</Table.Th>
                <Table.Th w={132}>
                  <VisuallyHidden>Actions</VisuallyHidden>
                </Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((r) => {
                const lacking = missing(r.permissions, can).length > 0;
                const editBlocker = lacking ? "It has permissions you don't hold." : null;
                const deleteBlocker =
                  editBlocker ??
                  (r.userCount > 0 ? `Assigned to ${r.userCount} ${r.userCount === 1 ? 'user' : 'users'}; remove it from them first.` : null);
                return (
                  <Table.Tr key={r.id}>
                    <Table.Td>
                      <Group gap="xs" wrap="nowrap">
                        <Text fw={500} size="sm">
                          {r.name}
                        </Text>
                        {r.system && <ToneBadge tone="neutral">System</ToneBadge>}
                      </Group>
                      {r.description && (
                        <Text size="xs" c="dimmed">
                          {r.description}
                        </Text>
                      )}
                    </Table.Td>
                    <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                      {r.permissions.length}
                    </Table.Td>
                    <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                      {r.userCount}
                    </Table.Td>
                    <Table.Td>
                      <Group gap={4} justify="flex-end" wrap="nowrap">
                        {r.system ? (
                          <ActionIcon variant="subtle" aria-label={`View ${r.name}`} onClick={() => setModal({ kind: 'view', role: r })}>
                            <IconEye size={18} />
                          </ActionIcon>
                        ) : (
                          <GuardedActionIcon
                            variant="subtle"
                            aria-label={`Edit ${r.name}`}
                            blocker={editBlocker}
                            onClick={() => setModal({ kind: 'edit', role: r })}
                          >
                            <IconPencil size={18} />
                          </GuardedActionIcon>
                        )}
                        <ActionIcon variant="subtle" aria-label={`Duplicate ${r.name}`} onClick={() => setModal({ kind: 'copy', role: r })}>
                          <IconCopy size={18} />
                        </ActionIcon>
                        {!r.system && (
                          <GuardedActionIcon
                            variant="subtle"
                            color="red.9"
                            aria-label={`Delete ${r.name}`}
                            blocker={deleteBlocker}
                            onClick={() => setDeleting(r)}
                          >
                            <IconTrash size={18} />
                          </GuardedActionIcon>
                        )}
                      </Group>
                    </Table.Td>
                  </Table.Tr>
                );
              })}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}

      {modal && <RoleFormModal mode={modal} onClose={() => setModal(null)} />}
      {deleting && <DeleteRoleModal role={deleting} onClose={() => setDeleting(null)} />}
    </Stack>
  );
}

function DeleteRoleModal({ role, onClose }: { role: Role; onClose: () => void }) {
  const del = useDeleteRole();
  return (
    <Modal opened onClose={onClose} title="Delete role?">
      <Stack>
        <Text>
          Delete <strong>{role.name}</strong>? The activity log keeps a record of it.
        </Text>
        {del.isError && (
          <Text c="var(--color-error-text)" size="sm" role="alert">
            {isApiError(del.error) ? del.error.message : "Couldn't delete. Please try again."}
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
              del.mutate(role.id, {
                onSuccess: () => {
                  notifications.show({ color: 'teal', message: `Deleted ${role.name}` });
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
