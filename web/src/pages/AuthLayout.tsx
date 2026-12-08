import { Box, Center, Paper, Stack, Text, Title } from '@mantine/core';
import type { ReactNode } from 'react';

/** Centered card used by the login and signup screens. */
export function AuthLayout({ title, subtitle, children }: { title: string; subtitle?: ReactNode; children: ReactNode }) {
  return (
    <Center mih="100vh" p="md">
      <Box w="100%" maw={440}>
        <Stack gap="lg">
          <Stack gap={4} align="center">
            <Text fw={700} c="pamsTeal.7" size="xl" ff="var(--font-heading)">
              PAMS
            </Text>
            <Title order={1} size="h2" ta="center">
              {title}
            </Title>
            {subtitle && (
              <Text c="dimmed" ta="center">
                {subtitle}
              </Text>
            )}
          </Stack>
          <Paper p="xl" withBorder>
            {children}
          </Paper>
        </Stack>
      </Box>
    </Center>
  );
}
