import { Button, Stack, Text, ThemeIcon, Title } from '@mantine/core';
import { IconLock, IconMapOff } from '@tabler/icons-react';
import type { ReactNode } from 'react';
import { Link } from 'react-router';

function StatusPage({ icon, title, children }: { icon: ReactNode; title: string; children: ReactNode }) {
  return (
    <Stack align="center" gap="md" py="xl" ta="center">
      <ThemeIcon size={56} radius="xl" variant="light">
        {icon}
      </ThemeIcon>
      <Title order={1} size="h2">
        {title}
      </Title>
      <Text c="dimmed" maw={480}>
        {children}
      </Text>
      <Button component={Link} to="/" variant="light">
        Back to home
      </Button>
    </Stack>
  );
}

export function ForbiddenPage() {
  return (
    <StatusPage icon={<IconLock size={28} />} title="You don't have access to this page">
      Ask an administrator in your organization to give you a role with the required permission.
    </StatusPage>
  );
}

export function NotFoundPage() {
  return (
    <StatusPage icon={<IconMapOff size={28} />} title="Page not found">
      The page you're looking for doesn't exist.
    </StatusPage>
  );
}
