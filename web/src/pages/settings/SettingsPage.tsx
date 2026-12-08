import { Alert, Button, Card, Center, Group, Loader, Modal, PasswordInput, Select, SimpleGrid, Stack, Text, TextInput, Title } from '@mantine/core';
import { useForm } from '@mantine/form';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle, IconAlertTriangle, IconCrown } from '@tabler/icons-react';
import { useMemo, useState } from 'react';
import { useOrg, useTransferOwnership, useUpdateOrg, useUsers, type OrgPatch } from '../../api/admin';
import type { Org } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { applyServerErrors } from '../../lib/forms';
import { currencyOptions, timezoneOptions } from '../../lib/intl';

export default function SettingsPage() {
  const org = useOrg();
  return (
    <Stack>
      <PageHeader title="Settings" />
      {org.isError ? (
        <LoadError what="settings" onRetry={() => void org.refetch()} />
      ) : !org.data ? (
        <Center py="xl">
          <Loader aria-label="Loading settings" />
        </Center>
      ) : (
        <>
          {/* Remount when the saved settings change, so the form starts from them. */}
          <OrgForm key={org.data.updatedAt} org={org.data} />
          <Ownership org={org.data} />
        </>
      )}
    </Stack>
  );
}

const FIELDS = ['name', 'currency', 'timezone'];

function OrgForm({ org }: { org: Org }) {
  const { can } = useAuth();
  const editable = can('org:update');
  const update = useUpdateOrg();
  const [formError, setFormError] = useState<string | null>(null);
  const currencies = useMemo(() => currencyOptions(), []);
  const timezones = useMemo(() => timezoneOptions(), []);
  const form = useForm({
    initialValues: { name: org.name, currency: org.currency, timezone: org.timezone },
    validate: { name: (v) => (v.trim().length >= 2 ? null : 'Use at least 2 characters') },
  });
  const v = form.getValues();

  const submit = (values: typeof v) => {
    setFormError(null);
    const patch: OrgPatch = {};
    if (values.name.trim() !== org.name) patch.name = values.name.trim();
    if (values.currency !== org.currency) patch.currency = values.currency;
    if (values.timezone !== org.timezone) patch.timezone = values.timezone;
    if (Object.keys(patch).length === 0) return;
    update.mutate(patch, {
      onSuccess: () => notifications.show({ color: 'teal', message: 'Settings saved' }),
      onError: (err) => setFormError(applyServerErrors(form, err, FIELDS)),
    });
  };

  return (
    <Card padding="lg" component="section" aria-labelledby="org-settings-title" maw={760}>
      <form noValidate onSubmit={form.onSubmit(submit)}>
        <Stack>
          <Title order={2} size="h4" id="org-settings-title">
            Organization
          </Title>
          {!editable && (
            <Text size="sm" c="dimmed">
              Only administrators can change these settings.
            </Text>
          )}
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <TextInput label="Name" required readOnly={!editable} {...form.getInputProps('name')} />
          <SimpleGrid cols={{ base: 1, sm: 2 }}>
            <Select
              label="Currency"
              data={currencies}
              searchable
              allowDeselect={false}
              readOnly={!editable}
              nothingFoundMessage="No matching currency"
              {...form.getInputProps('currency')}
            />
            <Select
              label="Timezone"
              description="Days in reports and lists run midnight to midnight here"
              data={timezones}
              searchable
              allowDeselect={false}
              limit={50}
              readOnly={!editable}
              nothingFoundMessage="No matching timezone"
              {...form.getInputProps('timezone')}
            />
          </SimpleGrid>
          {v.currency !== org.currency && (
            <Alert color="yellow" icon={<IconAlertTriangle size={18} />} title={`Switch from ${org.currency} to ${v.currency}?`}>
              Nothing is converted. Existing item prices will be read as {v.currency}, so check them after saving. Past sales
              keep the currency they were recorded in, and reports never add currencies together.
            </Alert>
          )}
          {editable && (
            <Group justify="flex-end">
              <Button type="submit" loading={update.isPending} disabled={!form.isDirty()}>
                Save settings
              </Button>
            </Group>
          )}
        </Stack>
      </form>
    </Card>
  );
}

function Ownership({ org }: { org: Org }) {
  const { profile, can } = useAuth();
  const users = useUsers(can('users:read'));
  const [transferring, setTransferring] = useState(false);
  const owner = users.data?.items.find((u) => u.isOwner);
  const ownerName = profile?.isOwner ? 'You' : (owner?.displayName ?? null);

  return (
    <Card padding="lg" component="section" aria-labelledby="ownership-title" maw={760}>
      <Stack gap="sm">
        <Title order={2} size="h4" id="ownership-title">
          Ownership
        </Title>
        <Group gap="xs">
          <IconCrown size={18} aria-hidden color="var(--color-text-muted)" />
          <Text size="sm">
            {ownerName ? (
              <>
                Owner: <strong>{ownerName}</strong>
              </>
            ) : (
              'The owner has every permission.'
            )}
          </Text>
        </Group>
        <Text size="sm" c="dimmed">
          The owner always has full access, can't be disabled, and is the only one who can transfer ownership or change the
          owner's password.
        </Text>
        {profile?.isOwner && (
          <Group>
            <Button variant="default" onClick={() => setTransferring(true)}>
              Transfer ownership…
            </Button>
          </Group>
        )}
      </Stack>
      {transferring && <TransferModal org={org} onClose={() => setTransferring(false)} />}
    </Card>
  );
}

function TransferModal({ org, onClose }: { org: Org; onClose: () => void }) {
  const { profile } = useAuth();
  const users = useUsers();
  const transfer = useTransferOwnership();
  const [formError, setFormError] = useState<string | null>(null);
  const form = useForm({
    initialValues: { newOwnerId: '', password: '' },
    validate: {
      newOwnerId: (v) => (v ? null : 'Choose the new owner'),
      password: (v) => (v ? null : 'Enter your password'),
    },
  });
  const candidates = (users.data?.items ?? [])
    .filter((u) => !u.disabled && u.id !== profile?.user.id)
    .map((u) => ({ value: u.id, label: `${u.displayName} (${u.email})` }));
  const chosen = users.data?.items.find((u) => u.id === form.getValues().newOwnerId);

  return (
    <Modal opened onClose={onClose} title={`Transfer ownership of ${org.name}`}>
      <form
        noValidate
        onSubmit={form.onSubmit((v) => {
          setFormError(null);
          transfer.mutate(v, {
            onSuccess: () => {
              notifications.show({ color: 'teal', title: 'Ownership transferred', message: `${chosen?.displayName} is now the owner.` });
              onClose();
            },
            onError: (err) => setFormError(applyServerErrors(form, err, ['newOwnerId', 'password'])),
          });
        })}
      >
        <Stack>
          <Text size="sm">
            You keep the Admin role until someone changes your roles, but only the new owner will be able to transfer
            ownership or change the owner's password.
          </Text>
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <Select
            label="New owner"
            placeholder={users.isPending ? 'Loading users…' : 'Choose an active user'}
            data={candidates}
            searchable
            required
            nothingFoundMessage="No other active users"
            data-autofocus
            {...form.getInputProps('newOwnerId')}
          />
          <PasswordInput label="Your password" required autoComplete="current-password" {...form.getInputProps('password')} />
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" color="red.9" loading={transfer.isPending}>
              Transfer ownership
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}
