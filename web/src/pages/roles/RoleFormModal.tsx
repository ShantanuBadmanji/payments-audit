import { Alert, Button, Checkbox, Fieldset, Group, Loader, Modal, Stack, Text, Textarea, TextInput } from '@mantine/core';
import { useForm } from '@mantine/form';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle, IconLock } from '@tabler/icons-react';
import { useState } from 'react';
import { usePermissionCatalog, useSaveRole, type PermissionInfo, type Role } from '../../api/admin';
import type { Permission } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { applyServerErrors } from '../../lib/forms';

/** What the modal does with its role. */
export type RoleModalMode =
  | { kind: 'new' }
  | { kind: 'edit'; role: Role }
  | { kind: 'view'; role: Role }
  | { kind: 'copy'; role: Role };

interface Values {
  name: string;
  description: string;
  permissions: Permission[];
}

function groupsOf(catalog: PermissionInfo[]): [string, PermissionInfo[]][] {
  const out = new Map<string, PermissionInfo[]>();
  for (const p of catalog) out.set(p.group, [...(out.get(p.group) ?? []), p]);
  return [...out];
}

export function RoleFormModal({ mode, onClose }: { mode: RoleModalMode; onClose: () => void }) {
  const { can } = useAuth();
  const catalog = usePermissionCatalog();
  const save = useSaveRole();
  const [formError, setFormError] = useState<string | null>(null);
  const source = mode.kind === 'new' ? null : mode.role;
  const readOnly = mode.kind === 'view';

  const form = useForm<Values>({
    initialValues: {
      name: mode.kind === 'copy' ? `${mode.role.name} (copy)` : (source?.name ?? ''),
      description: source?.description ?? '',
      // A copy keeps only what the caller may grant.
      permissions: (source?.permissions ?? []).filter((p) => mode.kind !== 'copy' || can(p)),
    },
    validate: {
      name: (v) => (v.trim() ? null : 'Enter a name'),
      permissions: (v) => (v.length > 0 ? null : 'Choose at least one permission'),
    },
  });

  const title = {
    new: 'New role',
    edit: `Edit ${source?.name}`,
    view: source?.name ?? '',
    copy: `Copy ${source?.name}`,
  }[mode.kind];

  const submit = (v: Values) => {
    setFormError(null);
    save.mutate(
      {
        id: mode.kind === 'edit' ? mode.role.id : undefined,
        input: { name: v.name.trim(), description: v.description.trim(), permissions: v.permissions },
      },
      {
        onSuccess: (r) => {
          notifications.show({ color: 'teal', message: `${mode.kind === 'edit' ? 'Saved' : 'Created'} ${r.name}` });
          onClose();
        },
        onError: (err) => setFormError(applyServerErrors(form, err, ['name', 'description', 'permissions'])),
      },
    );
  };

  const chosen = form.getValues().permissions;
  return (
    <Modal opened onClose={onClose} title={title} size="lg">
      <form noValidate onSubmit={form.onSubmit(submit)}>
        <Stack>
          {readOnly && (
            <Alert color="pamsSlate" icon={<IconLock size={18} />}>
              System roles can't be changed. Duplicate this role to make a custom one.
            </Alert>
          )}
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <TextInput label="Name" required={!readOnly} readOnly={readOnly} data-autofocus {...form.getInputProps('name')} />
          <Textarea
            label="Description"
            readOnly={readOnly}
            autosize
            minRows={2}
            maxLength={200}
            {...form.getInputProps('description')}
          />
          {catalog.isPending ? (
            <Loader size="sm" aria-label="Loading permissions" />
          ) : (
            <Checkbox.Group
              label="Permissions"
              description={readOnly ? undefined : `${chosen.length} selected. You can only grant permissions you hold.`}
              {...form.getInputProps('permissions')}
            >
              <Stack gap="sm" mt="xs">
                {groupsOf(catalog.data ?? []).map(([group, perms]) => (
                  <Fieldset key={group} legend={group} variant="filled" p="sm">
                    <Stack gap="xs">
                      {perms.map((p) => {
                        const lacking = !can(p.key);
                        return (
                          <Checkbox
                            key={p.key}
                            value={p.key}
                            label={p.description}
                            description={lacking && !readOnly ? `${p.key} · you don't hold this permission` : p.key}
                            disabled={readOnly || lacking}
                          />
                        );
                      })}
                    </Stack>
                  </Fieldset>
                ))}
              </Stack>
            </Checkbox.Group>
          )}
          {!readOnly && mode.kind === 'edit' && mode.role.userCount > 0 && (
            <Text size="sm" c="dimmed">
              Changes apply at once to the {mode.role.userCount} {mode.role.userCount === 1 ? 'user' : 'users'} with this role.
            </Text>
          )}
          <Group justify="flex-end" mt="sm">
            <Button variant="default" onClick={onClose}>
              {readOnly ? 'Close' : 'Cancel'}
            </Button>
            {!readOnly && (
              <Button type="submit" loading={save.isPending}>
                {mode.kind === 'edit' ? 'Save changes' : 'Create role'}
              </Button>
            )}
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}
