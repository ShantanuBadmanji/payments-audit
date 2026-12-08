import { Badge, Card, Group, SimpleGrid, Stack, Text, ThemeIcon, Title, UnstyledButton } from '@mantine/core';
import { Link } from 'react-router';
import { visibleNav } from '../app/nav';
import { useAuth } from '../auth/useAuth';

export function HomePage() {
  const { profile, can } = useAuth();
  if (!profile) return null;
  const { user, org, superAdmin } = profile;
  const links = visibleNav(can, superAdmin);

  return (
    <Stack gap="lg">
      <Stack gap={4}>
        <Title order={1} size="h2">
          Welcome, {user.displayName}
        </Title>
        {org ? (
          <Group gap="xs">
            <Text c="dimmed">{org.name}</Text>
            <Badge variant="light" color="pamsSlate">
              {org.currency}
            </Badge>
            <Badge variant="light" color="pamsSlate">
              {org.timezone}
            </Badge>
          </Group>
        ) : (
          <Text c="dimmed">Platform administration</Text>
        )}
      </Stack>

      {links.length === 0 ? (
        <Text>Your account has no permissions yet. Ask an administrator to assign you a role.</Text>
      ) : (
        <SimpleGrid cols={{ base: 1, xs: 2, md: 3 }}>
          {links.map((item) => (
            <UnstyledButton key={item.path} component={Link} to={item.path}>
              <Card padding="lg" h="100%">
                <Group wrap="nowrap">
                  <ThemeIcon size="lg" variant="light">
                    <item.icon size={20} aria-hidden />
                  </ThemeIcon>
                  <Text fw={600}>{item.label}</Text>
                </Group>
              </Card>
            </UnstyledButton>
          ))}
        </SimpleGrid>
      )}
    </Stack>
  );
}
