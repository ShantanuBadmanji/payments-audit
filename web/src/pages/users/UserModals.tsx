import { Alert, Button, Checkbox, Group, Modal, PasswordInput, Stack, Text, TextInput } from '@mantine/core';
import { useForm } from '@mantine/form';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle, IconInfoCircle } from '@tabler/icons-react';
import { useState } from 'react';
import { isApiError } from '../../api/client';
import { useCreateUser, useResetPassword, useUpdateUser, type Role, type UserPatch, type UserView } from '../../api/admin';
import { useAuth } from '../../auth/useAuth';
import { applyServerErrors, EMAIL_RE } from '../../lib/forms';
import { accessBlocker, missing } from '../../lib/permissions';

export const MIN_PASSWORD = 10;

const passwordRule = (v: string) =>
  v.length < MIN_PASSWORD ? `Use at least ${MIN_PASSWORD} characters` : v.length > 72 ? 'Use at most 72 characters' : null;

interface UserValues {
  displayName: string;
  email: string;
  password: string;
  roleIds: string[];
}

const USER_FIELDS = ['displayName', 'email', 'password', 'roleIds'];

/** Add (user = null) or edit a user. Mount it only while open. */
export function UserFormModal({ user, roles, onClose }: { user: UserView | null; roles: Role[]; onClose: () => void }) {
  const { can, profile } = useAuth();
  const create = useCreateUser();
  const update = useUpdateUser();
  const [formError, setFormError] = useState<string | null>(null);
  const rolesLocked = user ? accessBlocker(user, profile?.user.id ?? '', roles, can) : null;
  // The name follows the same guard, except that anyone may rename themselves.
  const nameLocked = user && user.id !== profile?.user.id && !user.isOwner ? rolesLocked : null;

  const form = useForm<UserValues>({
    initialValues: {
      displayName: user?.displayName ?? '',
      email: user?.email ?? '',
      password: '',
      roleIds: user?.roleIds ?? [],
    },
    validate: {
      displayName: (v) => (v.trim() ? null : 'Enter a name'),
      email: (v) => (user || EMAIL_RE.test(v.trim()) ? null : 'Enter a valid email address'),
      password: (v) => (user ? null : passwordRule(v)),
    },
  });

  const submit = (v: UserValues) => {
    setFormError(null);
    const onError = (err: unknown) => setFormError(applyServerErrors(form, err, USER_FIELDS));
    if (!user) {
      create.mutate(
        { displayName: v.displayName.trim(), email: v.email.trim(), password: v.password, roleIds: v.roleIds },
        {
          onSuccess: (u) => {
            notifications.show({ color: 'teal', title: `Added ${u.displayName}`, message: 'Share the password with them.' });
            onClose();
          },
          onError,
        },
      );
      return;
    }
    const patch: UserPatch = {};
    if (v.displayName.trim() !== user.displayName) patch.displayName = v.displayName.trim();
    const sameRoles = v.roleIds.length === user.roleIds.length && v.roleIds.every((id) => user.roleIds.includes(id));
    if (!rolesLocked && !sameRoles) patch.roleIds = v.roleIds;
    if (Object.keys(patch).length === 0) {
      onClose();
      return;
    }
    update.mutate(
      { id: user.id, patch },
      {
        onSuccess: (u) => {
          notifications.show({ color: 'teal', message: `Saved ${u.displayName}` });
          onClose();
        },
        onError,
      },
    );
  };

  return (
    <Modal opened onClose={onClose} title={user ? `Edit ${user.displayName}` : 'Add user'} size="lg">
      <form noValidate onSubmit={form.onSubmit(submit)}>
        <Stack>
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <TextInput label="Name" required data-autofocus disabled={Boolean(nameLocked)} {...form.getInputProps('displayName')} />
          {user ? (
            <TextInput label="Email" value={user.email} readOnly description="Email addresses can't be changed." />
          ) : (
            <>
              <TextInput label="Email" type="email" required autoComplete="off" {...form.getInputProps('email')} />
              <PasswordInput
                label="First password"
                required
                autoComplete="new-password"
                description={`At least ${MIN_PASSWORD} characters. Give it to them; they can change it from their account menu.`}
                {...form.getInputProps('password')}
              />
            </>
          )}
          {user?.isOwner && (
            <Alert color="pamsTeal" icon={<IconInfoCircle size={18} />}>
              {user.displayName} is the owner and has every permission, whatever their roles.
            </Alert>
          )}
          <Checkbox.Group
            label="Roles"
            description={
              rolesLocked && !user?.isOwner ? rolesLocked : "Their permissions are the combined permissions of these roles."
            }
            {...form.getInputProps('roleIds')}
          >
            <Stack gap="xs" mt="xs">
              {roles.map((r) => {
                const lacking = missing(r.permissions, can).length > 0;
                const held = user?.roleIds.includes(r.id) ?? false;
                return (
                  <Checkbox
                    key={r.id}
                    value={r.id}
                    label={r.name}
                    // A role you couldn't grant can still be removed (if you may manage the user).
                    disabled={Boolean(rolesLocked) || (lacking && !held)}
                    description={lacking && !held ? "Has permissions you don't hold" : r.description}
                  />
                );
              })}
            </Stack>
          </Checkbox.Group>
          <Group justify="flex-end" mt="sm">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={create.isPending || update.isPending}>
              {user ? 'Save changes' : 'Add user'}
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

export function ResetPasswordModal({ user, onClose }: { user: UserView; onClose: () => void }) {
  const reset = useResetPassword();
  const [formError, setFormError] = useState<string | null>(null);
  const form = useForm({
    initialValues: { password: '', confirm: '' },
    validate: {
      password: passwordRule,
      confirm: (v, all) => (v === all.password ? null : "The passwords don't match"),
    },
  });
  return (
    <Modal opened onClose={onClose} title={`Reset password for ${user.displayName}`}>
      <form
        noValidate
        onSubmit={form.onSubmit((v) => {
          setFormError(null);
          reset.mutate(
            { id: user.id, password: v.password },
            {
              onSuccess: () => {
                notifications.show({
                  color: 'teal',
                  title: 'Password reset',
                  message: `${user.displayName} has been signed out and must use the new password.`,
                });
                onClose();
              },
              onError: (err) => setFormError(applyServerErrors(form, err, ['password'])),
            },
          );
        })}
      >
        <Stack>
          <Text size="sm">They'll be signed out on every device. Give them the new password.</Text>
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <PasswordInput label="New password" required data-autofocus autoComplete="new-password" {...form.getInputProps('password')} />
          <PasswordInput label="Repeat new password" required autoComplete="new-password" {...form.getInputProps('confirm')} />
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={reset.isPending}>
              Reset password
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

/** Confirms disabling or enabling a user. */
export function AccessModal({ user, onClose }: { user: UserView; onClose: () => void }) {
  const update = useUpdateUser();
  const disabling = !user.disabled;
  const verb = disabling ? 'Disable' : 'Enable';
  return (
    <Modal opened onClose={onClose} title={`${verb} ${user.displayName}?`}>
      <Stack>
        <Text>
          {disabling
            ? "They'll be signed out at once and can't sign in until you enable them again. Everything they recorded stays, with their name on it."
            : 'They can sign in again with their current password.'}
        </Text>
        {update.isError && (
          <Text c="var(--color-error-text)" size="sm" role="alert">
            {isApiError(update.error) ? update.error.message : "Couldn't save. Please try again."}
          </Text>
        )}
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose} data-autofocus>
            Cancel
          </Button>
          <Button
            color={disabling ? 'red.9' : undefined}
            loading={update.isPending}
            onClick={() =>
              update.mutate(
                { id: user.id, patch: { disabled: disabling } },
                {
                  onSuccess: () => {
                    notifications.show({ color: 'teal', message: `${disabling ? 'Disabled' : 'Enabled'} ${user.displayName}` });
                    onClose();
                  },
                },
              )
            }
          >
            {verb}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
