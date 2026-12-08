import { QueryClient } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import { vi } from 'vitest';
import type { Customer, Item, LineItem, Page, Permission, Profile, Transaction } from '../api/types';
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

type MockHandler = (body: unknown, url: URL) => { status: number; body?: unknown };

/**
 * Installs a fetch mock that answers by "METHOD /path?query" (path without
 * /api/v1). A key without a query string matches any query.
 */
export function mockFetch(routes: Record<string, MockHandler>) {
  const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const raw = typeof input === 'string' ? input : input.toString();
    const url = new URL(raw, 'http://localhost');
    const path = url.pathname.replace('/api/v1', '');
    const method = init?.method ?? 'GET';
    const key = `${method} ${path}${url.search}`;
    const handler = routes[key] ?? routes[`${method} ${path}`];
    if (!handler) return new Response(JSON.stringify({ error: `unmocked ${key}` }), { status: 404 });
    const { status, body } = handler(init?.body ? JSON.parse(String(init.body)) : undefined, url);
    return new Response(status === 204 ? null : JSON.stringify(body ?? {}), {
      status,
      headers: { 'Content-Type': 'application/json' },
    });
  });
  vi.stubGlobal('fetch', fn);
  return fn;
}

export function makeCustomer(overrides: Partial<Customer> = {}): Customer {
  return {
    id: 'c1',
    orgId: 'o1',
    displayName: 'Bob Smith',
    slug: 'bob-smith',
    associations: [],
    tags: [],
    creditBalance: 0,
    createdAt: '2026-01-01T00:00:00Z',
    createdBy: 'u1',
    updatedAt: '2026-01-01T00:00:00Z',
    updatedBy: 'u1',
    ...overrides,
  };
}

export function makeItem(overrides: Partial<Item> = {}): Item {
  return {
    id: 'i1',
    orgId: 'o1',
    name: 'Espresso',
    slug: 'espresso',
    price: 300,
    group: 'coffee',
    tags: ['hot'],
    createdAt: '2026-01-01T00:00:00Z',
    createdBy: 'u1',
    updatedAt: '2026-01-01T00:00:00Z',
    updatedBy: 'u1',
    ...overrides,
  };
}

export function page<T>(items: T[], extra: Partial<Page<T>> = {}): Page<T> {
  return { items, ...extra };
}

/** Requests the fetch mock received for "METHOD /path" (ignoring the query). */
export function callsTo(fetchMock: ReturnType<typeof mockFetch>, method: string, path: string) {
  return fetchMock.mock.calls
    .filter(([input, init]) => {
      const url = new URL(String(input), 'http://localhost');
      return (init?.method ?? 'GET') === method && url.pathname === `/api/v1${path}`;
    })
    .map(([input, init]) => ({
      url: new URL(String(input), 'http://localhost'),
      body: init?.body ? (JSON.parse(String(init.body)) as unknown) : undefined,
    }));
}

export function makeLine(overrides: Partial<LineItem> = {}): LineItem {
  return {
    lineId: 'l1',
    itemId: 'i1',
    name: 'Espresso',
    price: 300,
    group: 'coffee',
    tags: [],
    quantity: 1,
    fulfillmentStatus: 'PENDING',
    deliveredQty: 0,
    shortQty: 0,
    updatedAt: '2026-03-08T04:30:00Z',
    updatedBy: 'u1',
    updatedByName: 'Cass Cashier',
    ...overrides,
  };
}

export function makeTransaction(overrides: Partial<Transaction> = {}): Transaction {
  const lineItems = overrides.lineItems ?? [makeLine()];
  return {
    id: 't1',
    orgId: 'o1',
    customer: { id: 'c2', displayName: 'Alice Smith', slug: 'alice-smith' },
    currency: 'USD',
    total: lineItems.reduce((s, l) => s + l.price * l.quantity, 0),
    creditApplied: 0,
    paymentMethod: 'CASH',
    deprecated: false,
    version: 1,
    createdAt: '2026-03-08T04:30:00Z',
    createdBy: 'u1',
    createdByName: 'Cass Cashier',
    updatedAt: '2026-03-08T04:30:00Z',
    updatedBy: 'u1',
    updatedByName: 'Cass Cashier',
    ...overrides,
    lineItems,
  };
}
