import { AppShell, Avatar, Badge, Burger, Group, Menu, NavLink, Text, UnstyledButton } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { IconChevronDown, IconHome, IconKey, IconLogout } from '@tabler/icons-react';
import { useState } from 'react';
import { Link, Outlet, useLocation } from 'react-router';
import { useAuth } from '../auth/useAuth';
import { ChangePasswordModal } from '../components/ChangePasswordModal';
import { visibleNav } from './nav';

function initials(name: string) {
  return name
    .split(' ')
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]?.toUpperCase())
    .join('');
}

export function AppLayout() {
  const { profile, can, logout } = useAuth();
  const [opened, { toggle, close }] = useDisclosure();
  const location = useLocation();
  const [changingPassword, setChangingPassword] = useState(false);
  if (!profile) return null;

  const items = visibleNav(can, profile.superAdmin);
  const isActive = (path: string) => location.pathname === path || location.pathname.startsWith(`${path}/`);

  return (
    <AppShell
      header={{ height: 56 }}
      navbar={{ width: 240, breakpoint: 'sm', collapsed: { mobile: !opened } }}
      padding="md"
    >
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between" wrap="nowrap">
          <Group gap="sm" wrap="nowrap">
            <Burger opened={opened} onClick={toggle} hiddenFrom="sm" size="sm" aria-label="Toggle navigation" />
            <Text component={Link} to="/" fw={700} c="pamsTeal.7" ff="var(--font-heading)" size="lg">
              PAMS
            </Text>
            {profile.org && (
              <Text c="dimmed" truncate visibleFrom="xs">
                {profile.org.name}
              </Text>
            )}
          </Group>

          {/* Fixed, like the header it hangs from: positioned absolutely, phones
              placed it off-screen from the second open on (and widened the page). */}
          <Menu position="bottom-end" width={240} floatingStrategy="fixed">
            <Menu.Target>
              <UnstyledButton aria-label="Account menu">
                <Group gap="xs" wrap="nowrap">
                  <Avatar size="sm" color="pamsTeal" radius="xl">
                    {initials(profile.user.displayName)}
                  </Avatar>
                  <Text size="sm" fw={500} visibleFrom="xs">
                    {profile.user.displayName}
                  </Text>
                  <IconChevronDown size={14} aria-hidden />
                </Group>
              </UnstyledButton>
            </Menu.Target>
            <Menu.Dropdown>
              <Menu.Label>
                <Text size="sm" fw={500} c="var(--color-text)">
                  {profile.user.displayName}
                </Text>
                <Text size="xs" c="dimmed" truncate>
                  {profile.user.email}
                </Text>
                {(profile.isOwner || profile.superAdmin) && (
                  <Badge mt={4} size="xs" variant="light">
                    {profile.superAdmin ? 'Platform admin' : 'Owner'}
                  </Badge>
                )}
              </Menu.Label>
              <Menu.Divider />
              {/* Platform admins change their password with pamsctl. */}
              {!profile.superAdmin && (
                <Menu.Item leftSection={<IconKey size={16} aria-hidden />} onClick={() => setChangingPassword(true)}>
                  Change password
                </Menu.Item>
              )}
              {/* Clearing the session makes RequireAuth redirect to /login. */}
              <Menu.Item leftSection={<IconLogout size={16} aria-hidden />} onClick={() => void logout()}>
                Sign out
              </Menu.Item>
            </Menu.Dropdown>
          </Menu>
        </Group>
      </AppShell.Header>

      <AppShell.Navbar p="xs" aria-label="Main navigation">
        <NavLink
          component={Link}
          to="/"
          label="Home"
          leftSection={<IconHome size={18} aria-hidden />}
          active={location.pathname === '/'}
          onClick={close}
        />
        {items.map((item) => (
          <NavLink
            key={item.path}
            component={Link}
            to={item.path}
            label={item.label}
            leftSection={<item.icon size={18} aria-hidden />}
            active={isActive(item.path)}
            onClick={close}
          />
        ))}
      </AppShell.Navbar>

      <AppShell.Main>
        <Outlet />
      </AppShell.Main>
      {changingPassword && <ChangePasswordModal onClose={() => setChangingPassword(false)} />}
    </AppShell>
  );
}
