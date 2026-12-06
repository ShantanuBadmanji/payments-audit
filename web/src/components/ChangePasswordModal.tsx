import { Alert, Button, Group, Modal, PasswordInput, Stack, Text } from '@mantine/core';
import { useForm } from '@mantine/form';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle } from '@tabler/icons-react';
import { useState } from 'react';
import { useChangeOwnPassword } from '../api/admin';
import { applyServerErrors } from '../lib/forms';

const MIN_PASSWORD = 10;

/** Changes the signed-in user's password; other sessions are signed out. */
export function ChangePasswordModal({ onClose }: { onClose: () => void }) {
  const change = useChangeOwnPassword();
  const [formError, setFormError] = useState<string | null>(null);
  const form = useForm({
    initialValues: { currentPassword: '', newPassword: '', confirm: '' },
    validate: {
      currentPassword: (v) => (v ? null : 'Enter your current password'),
      newPassword: (v, all) =>
        v.length < MIN_PASSWORD
          ? `Use at least ${MIN_PASSWORD} characters`
          : v.length > 72
            ? 'Use at most 72 characters'
            : v === all.currentPassword
              ? 'Choose a password different from the current one'
              : null,
      confirm: (v, all) => (v === all.newPassword ? null : "The passwords don't match"),
    },
  });
  return (
    <Modal opened onClose={onClose} title="Change password">
      <form
        noValidate
        onSubmit={form.onSubmit((v) => {
          setFormError(null);
          change.mutate(
            { currentPassword: v.currentPassword, newPassword: v.newPassword },
            {
              onSuccess: () => {
                notifications.show({
                  color: 'teal',
                  title: 'Password changed',
                  message: 'You stay signed in here; other devices were signed out.',
                });
                onClose();
              },
              onError: (err) => setFormError(applyServerErrors(form, err, ['currentPassword', 'newPassword'])),
            },
          );
        })}
      >
        <Stack>
          <Text size="sm">Other devices where you're signed in will be signed out.</Text>
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <PasswordInput label="Current password" required data-autofocus autoComplete="current-password" {...form.getInputProps('currentPassword')} />
          <PasswordInput
            label="New password"
            description={`At least ${MIN_PASSWORD} characters`}
            required
            autoComplete="new-password"
            {...form.getInputProps('newPassword')}
          />
          <PasswordInput label="Repeat new password" required autoComplete="new-password" {...form.getInputProps('confirm')} />
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={change.isPending}>
              Change password
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}
