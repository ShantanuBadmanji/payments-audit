import { Alert, Anchor, Button, Divider, PasswordInput, Select, SimpleGrid, Stack, Text, TextInput } from '@mantine/core';
import { useForm } from '@mantine/form';
import { IconAlertCircle } from '@tabler/icons-react';
import { useMutation } from '@tanstack/react-query';
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { signup, type SignupInput } from '../api/auth';
import { useAuth } from '../auth/useAuth';
import { applyServerErrors, EMAIL_RE } from '../lib/forms';
import { browserTimezone, currencyOptions, timezoneOptions } from '../lib/intl';
import { AuthLayout } from './AuthLayout';

const MIN_PASSWORD = 10;
const MAX_PASSWORD = 72;
const FIELDS: (keyof SignupInput)[] = ['orgName', 'currency', 'timezone', 'displayName', 'email', 'password'];

export function SignupPage() {
  const { setProfile } = useAuth();
  const [formError, setFormError] = useState<string | null>(null);
  const currencies = useMemo(() => currencyOptions(), []);
  const timezones = useMemo(() => timezoneOptions(), []);

  const form = useForm<SignupInput>({
    mode: 'uncontrolled',
    initialValues: {
      orgName: '',
      currency: 'USD',
      timezone: browserTimezone(),
      displayName: '',
      email: '',
      password: '',
    },
    validate: {
      orgName: (v) => (v.trim().length >= 2 ? null : 'Enter your business name (at least 2 characters)'),
      currency: (v) => (v ? null : 'Choose a currency'),
      timezone: (v) => (v ? null : 'Choose a timezone'),
      displayName: (v) => (v.trim() ? null : 'Enter your name'),
      email: (v) => (EMAIL_RE.test(v.trim()) ? null : 'Enter a valid email'),
      password: (v) =>
        v.length < MIN_PASSWORD
          ? `Use at least ${MIN_PASSWORD} characters`
          : new TextEncoder().encode(v).length > MAX_PASSWORD
            ? `Use at most ${MAX_PASSWORD} characters`
            : null,
    },
  });

  // On success RedirectIfAuthed sends the new owner to the home page.
  const mutation = useMutation({
    mutationFn: signup,
    onSuccess: setProfile,
    onError: (err) => setFormError(applyServerErrors(form, err, FIELDS)),
  });

  return (
    <AuthLayout
      title="Create your organization"
      subtitle="You'll be the owner, with full access. You can add staff afterwards."
    >
      <form
        noValidate
        onSubmit={form.onSubmit((v) => {
          setFormError(null);
          mutation.mutate({ ...v, orgName: v.orgName.trim(), displayName: v.displayName.trim(), email: v.email.trim() });
        })}
      >
        <Stack>
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <TextInput
            label="Business name"
            placeholder="e.g. Corner Café"
            required
            autoFocus
            key={form.key('orgName')}
            {...form.getInputProps('orgName')}
          />
          <SimpleGrid cols={{ base: 1, xs: 2 }}>
            <Select
              label="Currency"
              data={currencies}
              searchable
              required
              allowDeselect={false}
              nothingFoundMessage="No matching currency"
              key={form.key('currency')}
              {...form.getInputProps('currency')}
            />
            <Select
              label="Timezone"
              description="Used for daily reports"
              data={timezones}
              searchable
              required
              allowDeselect={false}
              limit={50}
              nothingFoundMessage="No matching timezone"
              key={form.key('timezone')}
              {...form.getInputProps('timezone')}
            />
          </SimpleGrid>
          <Divider label="Your account" labelPosition="left" />
          <TextInput
            label="Your name"
            autoComplete="name"
            required
            key={form.key('displayName')}
            {...form.getInputProps('displayName')}
          />
          <TextInput
            label="Email"
            type="email"
            autoComplete="username"
            required
            key={form.key('email')}
            {...form.getInputProps('email')}
          />
          <PasswordInput
            label="Password"
            description={`At least ${MIN_PASSWORD} characters`}
            autoComplete="new-password"
            required
            key={form.key('password')}
            {...form.getInputProps('password')}
          />
          <Button type="submit" loading={mutation.isPending} fullWidth>
            Create organization
          </Button>
          <Text size="sm" ta="center">
            Already have an account?{' '}
            <Anchor component={Link} to="/login">
              Sign in
            </Anchor>
          </Text>
        </Stack>
      </form>
    </AuthLayout>
  );
}
