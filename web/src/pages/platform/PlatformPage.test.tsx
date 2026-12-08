import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { makeOrgSummary, staff } from '../../test/admin';
import { callsTo, makeProfile, mockFetch, page, renderApp } from '../../test/utils';
import PlatformPage from './PlatformPage';

const ops = makeProfile({ org: null, superAdmin: true, permissions: [] });

function mockServer() {
  return mockFetch({
    'GET /platform/orgs': () => ({
      status: 200,
      body: page([makeOrgSummary(), makeOrgSummary({ id: 'o2', name: 'Kiosk 9', status: 'suspended', ownerName: 'Kim', userCount: 1 })]),
    }),
    'PATCH /platform/orgs/o1': (body) => ({ status: 200, body: { ...makeOrgSummary(), ...(body as object) } }),
    'GET /platform/orgs/o1/users': () => ({ status: 200, body: page(staff()) }),
    'POST /platform/orgs/o1/transfer-ownership': () => ({ status: 200, body: makeOrgSummary({ ownerId: 'u2' }) }),
  });
}

const row = async (name: string) => (await screen.findByText(name)).closest('tr') as HTMLElement;

describe('PlatformPage', () => {
  it('lists organizations with their owner and status', async () => {
    mockServer();
    renderApp(<PlatformPage />, { profile: ops });
    expect(within(await row('Corner Café')).getByText('olive@example.com')).toBeInTheDocument();
    expect(within(await row('Kiosk 9')).getByText('Suspended')).toBeInTheDocument();
  });

  it('suspends an organization after confirming', async () => {
    const fetchMock = mockServer();
    renderApp(<PlatformPage />, { profile: ops });
    await userEvent.click(within(await row('Corner Café')).getByRole('button', { name: 'Actions for Corner Café' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Suspend' }));
    const dialog = await screen.findByRole('dialog', { name: 'Suspend Corner Café?' });
    expect(within(dialog).getByText(/4 users are blocked at once/)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Suspend' }));
    await waitFor(() => expect(callsTo(fetchMock, 'PATCH', '/platform/orgs/o1')[0]?.body).toEqual({ status: 'suspended' }));
  });

  it('moves ownership to another active user', async () => {
    const fetchMock = mockServer();
    renderApp(<PlatformPage />, { profile: ops });
    await userEvent.click(within(await row('Corner Café')).getByRole('button', { name: 'Actions for Corner Café' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Transfer ownership' }));
    const dialog = await screen.findByRole('dialog', { name: 'Transfer ownership of Corner Café' });
    await userEvent.click(within(dialog).getByRole('combobox', { name: 'New owner' }));
    expect(screen.queryByRole('option', { name: /Olive Owner/ })).not.toBeInTheDocument();
    await userEvent.click(await screen.findByRole('option', { name: /Bob Till/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Transfer ownership' }));
    await waitFor(() =>
      expect(callsTo(fetchMock, 'POST', '/platform/orgs/o1/transfer-ownership')[0]?.body).toEqual({ newOwnerId: 'u2' }),
    );
  });
});
