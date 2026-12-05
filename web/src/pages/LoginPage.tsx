import { Alert, Anchor, Button, PasswordInput, Stack, Text, TextInput } from '@mantine/core';
import { useForm } from '@mantine/form';
import { IconAlertCircle } from '@tabler/icons-react';
import { useMutation } from '@tanstack/react-query';
import { useState } from 'react';
import { Link } from 'react-router';
import { login, type LoginInput } from '../api/auth';
import { useAuth } from '../auth/useAuth';
import { applyServerErrors, EMAIL_RE } from '../lib/forms';
import { AuthLayout } from './AuthLayout';

export function LoginPage() {
  const { setProfile } = useAuth();
  const [formError, setFormError] = useState<string | null>(null);

  const form = useForm<LoginInput>({
    mode: 'uncontrolled',
    initialValues: { email: '', password: '' },
    validate: {
      email: (v) => (!v.trim() ? 'Email is required' : EMAIL_RE.test(v.trim()) ? null : 'Enter a valid email'),
      password: (v) => (v ? null : 'Password is required'),
    },
  });

  // On success RedirectIfAuthed sends the user on (to where they were headed).
  const mutation = useMutation({
    mutationFn: login,
    onSuccess: setProfile,
    onError: (err) => setFormError(applyServerErrors(form, err, ['email', 'password'])),
  });

  return (
    <AuthLayout title="Sign in" subtitle="Payments Audit Management System">
      <form
        noValidate
        onSubmit={form.onSubmit((values) => {
          setFormError(null);
          mutation.mutate({ email: values.email.trim(), password: values.password });
        })}
      >
        <Stack>
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <TextInput
            label="Email"
            type="email"
            autoComplete="username"
            required
            autoFocus
            key={form.key('email')}
            {...form.getInputProps('email')}
          />
          <PasswordInput
            label="Password"
            autoComplete="current-password"
            required
            key={form.key('password')}
            {...form.getInputProps('password')}
          />
          <Button type="submit" loading={mutation.isPending} fullWidth>
            Sign in
          </Button>
          <Text size="sm" ta="center">
            New business?{' '}
            <Anchor component={Link} to="/signup">
              Create an organization
            </Anchor>
          </Text>
        </Stack>
      </form>
    </AuthLayout>
  );
}
