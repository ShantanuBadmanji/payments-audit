import { MantineProvider } from '@mantine/core';
import { Notifications } from '@mantine/notifications';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { isApiError } from '../api/client';
import { AuthProvider } from '../auth/AuthProvider';
import { cssVariablesResolver, theme } from '../theme/theme';

export function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        refetchOnWindowFocus: false,
        // Retry network and 5xx errors; 4xx answers won't change on retry.
        retry: (count, err) => (isApiError(err) && err.status < 500 ? false : count < 2),
      },
      mutations: { retry: false },
    },
  });
}

/** App-wide providers (everything except the router). */
export function Providers({ client, children, env }: { client: QueryClient; children: ReactNode; env?: 'test' }) {
  return (
    <MantineProvider theme={theme} cssVariablesResolver={cssVariablesResolver} forceColorScheme="light" env={env}>
      <Notifications position="top-right" />
      <QueryClientProvider client={client}>
        <AuthProvider>{children}</AuthProvider>
      </QueryClientProvider>
    </MantineProvider>
  );
}
