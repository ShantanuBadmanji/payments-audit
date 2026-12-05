import { QueryClient } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import { vi } from 'vitest';
import type { Permission, Profile } from '../api/types';
import { Providers } from '../app/Providers';
import { ME_QUERY_KEY } from '../auth/AuthProvider';

export function makeProfile(overrides: Partial<Profile> & { permissions?: Permission[] } = {}): Profile {
  return {
    user: {
      id: 'u1',
      orgId: 'o1',
      email: 'cass@example.com',
      displayName: 'Cass Cashier',
      roleIds: ['r1'],
      disabled: false,
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
    },
    org: {
      id: 'o1',
      name: 'Corner Café',
      currency: 'USD',
      timezone: 'Asia/Kolkata',
      ownerId: 'someone-else',
      status: 'active',
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
    },
    permissions: [],
    isOwner: false,
    superAdmin: false,
    ...overrides,
  };
}

/**
 * Renders ui with every app provider. `profile` seeds the session: a Profile
 * means signed in, null means signed out (no /me request is made).
 */
export function renderApp(ui: ReactNode, { route = '/', profile = null }: { route?: string; profile?: Profile | null } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  client.setQueryData(ME_QUERY_KEY, profile);
  return {
    client,
    ...render(
      <MemoryRouter initialEntries={[route]}>
        <Providers client={client} env="test">
          {ui}
        </Providers>
      </MemoryRouter>,
    ),
  };
}

/** Installs a fetch mock that answers by "METHOD /path" (path without /api/v1). */
export function mockFetch(routes: Record<string, (body: unknown) => { status: number; body?: unknown }>) {
  const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString();
    const key = `${init?.method ?? 'GET'} ${url.replace('/api/v1', '')}`;
    const handler = routes[key];
    if (!handler) return new Response(JSON.stringify({ error: `unmocked ${key}` }), { status: 404 });
    const { status, body } = handler(init?.body ? JSON.parse(String(init.body)) : undefined);
    return new Response(status === 204 ? null : JSON.stringify(body ?? {}), {
      status,
      headers: { 'Content-Type': 'application/json' },
    });
  });
  vi.stubGlobal('fetch', fn);
  return fn;
}
