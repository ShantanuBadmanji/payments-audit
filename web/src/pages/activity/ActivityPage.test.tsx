import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { makeEntry, staff } from '../../test/admin';
import { callsTo, makeProfile, mockFetch, page, renderApp } from '../../test/utils';
import ActivityPage from './ActivityPage';

const auditor = makeProfile({ permissions: ['audit:read', 'users:read', 'transactions:read'] });

function mockServer() {
  return mockFetch({
    'GET /users': () => ({ status: 200, body: page(staff()) }),
    'GET /audit': (_, url) => {
      const entity = url.searchParams.get('entity');
      const all = [
        makeEntry(),
        makeEntry({
          id: 'a2',
          action: 'disable',
          entity: 'user',
          entityId: 'u3',
          summary: 'Dan Gone: disabled',
          changes: [{ field: 'disabled', before: false, after: true }],
        }),
        makeEntry({ id: 'a3', action: 'create', entity: 'role', summary: 'Stock keeper', changes: [{ field: 'permissions', before: null, after: ['items:read', 'items:write'] }] }),
      ];
      return { status: 200, body: page(entity ? all.filter((e) => e.entity === entity) : all) };
    },
  });
}

describe('ActivityPage', () => {
  it('lists who did what, with the changes spelled out', async () => {
    mockServer();
    renderApp(<ActivityPage />, { profile: auditor });

    const latte = (await screen.findByText('Latte')).closest('tr') as HTMLElement;
    expect(within(latte).getByText('Edited')).toBeInTheDocument();
    expect(within(latte).getByText('Olive Owner')).toBeInTheDocument();
    await userEvent.click(within(latte).getByRole('button', { name: /^Show changes/ }));
    expect(await screen.findByText('$4.00')).toBeInTheDocument();
    expect(screen.getByText('$4.50')).toBeInTheDocument();
    expect(screen.getByText('Price')).toBeInTheDocument();

    const role = (await screen.findByText('Stock keeper')).closest('tr') as HTMLElement;
    await userEvent.click(within(role).getByRole('button', { name: /^Show changes/ }));
    expect(await screen.findByText('items:read, items:write')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: 'Value' })).toBeInTheDocument();
  });

  it('filters by record type and person', async () => {
    const fetchMock = mockServer();
    renderApp(<ActivityPage />, { profile: auditor });
    await screen.findByText('Latte');

    await userEvent.click(screen.getByRole('combobox', { name: 'Record type' }));
    await userEvent.click(await screen.findByRole('option', { name: 'User' }));
    await waitFor(() => expect(screen.queryByText('Latte')).not.toBeInTheDocument());
    expect(screen.getByText('Dan Gone: disabled')).toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/audit').at(-1)!.url.searchParams.get('entity')).toBe('user');

    await userEvent.click(screen.getByRole('combobox', { name: 'Who' }));
    await userEvent.click(await screen.findByRole('option', { name: 'Olive Owner' }));
    await waitFor(() => expect(callsTo(fetchMock, 'GET', '/audit').at(-1)!.url.searchParams.get('actorId')).toBe('u0'));
  });

  it('hides the person filter without users:read', async () => {
    mockServer();
    renderApp(<ActivityPage />, { profile: makeProfile({ permissions: ['audit:read'] }) });
    await screen.findByText('Latte');
    expect(screen.queryByRole('combobox', { name: 'Who' })).not.toBeInTheDocument();
  });
});
