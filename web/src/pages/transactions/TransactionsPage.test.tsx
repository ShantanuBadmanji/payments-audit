import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { todayIn } from '../../lib/dates';
import {
  callsTo,
  makeItem,
  makeLine,
  makeProfile,
  makeTransaction,
  mockFetch,
  page,
  renderApp,
} from '../../test/utils';
import TransactionsPage from './TransactionsPage';

const manager = makeProfile({
  permissions: [
    'transactions:read',
    'transactions:edit',
    'transactions:deprecate',
    'audit:read',
    'items:read',
    'customers:read',
  ],
});
const cashier = makeProfile({ permissions: ['transactions:read'] });
const txn = makeTransaction({
  lineItems: [
    makeLine({ lineId: 'l1', name: 'Espresso', price: 300, quantity: 2 }),
    makeLine({ lineId: 'l2', itemId: 'i3', name: 'Croissant', price: 350, quantity: 1, fulfillmentStatus: 'FULFILLED' }),
  ],
});

function mockTxns(extra: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    'GET /transactions': () => ({ status: 200, body: page([txn]) }),
    'GET /transactions/t1': () => ({ status: 200, body: txn }),
    'GET /audit': () => ({
      status: 200,
      body: page([
        {
          id: 'a1',
          actorId: 'u1',
          actorName: 'Cass Cashier',
          action: 'create',
          entity: 'transaction',
          entityId: 't1',
          summary: 'Alice Smith: Espresso ×2, Croissant ×1 (9.50 USD)',
          at: '2026-03-08T04:30:00Z',
        },
      ]),
    }),
    'GET /items': () => ({ status: 200, body: page([makeItem()]) }),
    ...extra,
  });
}

async function openDrawer() {
  await userEvent.click(await screen.findByRole('button', { name: 'Alice Smith' }));
  return screen.findByRole('dialog', { name: 'Sale to Alice Smith' });
}

describe('TransactionsPage', () => {
  it("lists today's transactions in the org timezone with status summaries", async () => {
    const fetchMock = mockTxns();
    renderApp(<TransactionsPage />, { profile: manager });

    const row = (await screen.findByRole('button', { name: 'Alice Smith' })).closest('tr')!;
    expect(within(row).getByText('Espresso ×2, Croissant')).toBeInTheDocument();
    expect(within(row).getByText('$9.50')).toBeInTheDocument();
    expect(within(row).getByText('1 pending')).toBeInTheDocument();

    const url = callsTo(fetchMock, 'GET', '/transactions')[0].url;
    const today = todayIn('Asia/Kolkata');
    expect(url.searchParams.get('start')).toBe(today);
    expect(url.searchParams.get('end')).toBe(today);
  });

  it('edits a pending line and sends the version it started from', async () => {
    const fetchMock = mockTxns({
      'PATCH /transactions/t1': () => ({ status: 200, body: { ...txn, version: 2 } }),
    });
    renderApp(<TransactionsPage />, { profile: manager });
    const drawer = await openDrawer();
    expect(await within(drawer).findByText(/Recorded by Cass Cashier/)).toBeInTheDocument();

    await userEvent.click(within(drawer).getByRole('button', { name: 'Edit' }));
    expect(within(drawer).getByLabelText('Croissant is fulfilled and locked')).toBeInTheDocument();
    expect(within(drawer).queryByRole('button', { name: 'Remove Croissant' })).not.toBeInTheDocument();

    await userEvent.click(within(drawer).getByRole('combobox', { name: 'Quantity of Espresso' }));
    await userEvent.click(await screen.findByRole('option', { name: '3' }));
    expect(within(drawer).getByText('$12.50')).toBeInTheDocument();
    await userEvent.click(within(drawer).getByRole('button', { name: 'Save changes' }));

    await waitFor(() => expect(within(drawer).getByRole('button', { name: 'Edit' })).toBeInTheDocument());
    expect(callsTo(fetchMock, 'PATCH', '/transactions/t1')[0].body).toEqual({
      version: 1,
      lines: [
        { lineId: 'l1', quantity: 3 },
        { lineId: 'l2', quantity: 1 },
      ],
    });
  });

  it('explains when someone else changed the transaction first', async () => {
    mockTxns({
      'PATCH /transactions/t1': () => ({
        status: 409,
        body: { error: 'this transaction was changed by someone else', details: { currentVersion: 2 } },
      }),
    });
    renderApp(<TransactionsPage />, { profile: manager });
    const drawer = await openDrawer();
    await userEvent.click(within(drawer).getByRole('button', { name: 'Edit' }));
    await userEvent.click(within(drawer).getByRole('button', { name: 'Remove Espresso' }));
    await userEvent.click(within(drawer).getByRole('button', { name: 'Save changes' }));
    expect(await within(drawer).findByRole('alert')).toHaveTextContent('Someone else changed this transaction');
    expect(within(drawer).getByRole('button', { name: 'Reload the latest version' })).toBeInTheDocument();
  });

  it('deprecates only with a reason', async () => {
    const fetchMock = mockTxns({
      'POST /transactions/t1/deprecate': (body) => ({
        status: 200,
        body: { ...txn, deprecated: true, deprecatedReason: (body as { reason: string }).reason },
      }),
    });
    renderApp(<TransactionsPage />, { profile: manager });
    const drawer = await openDrawer();
    await userEvent.click(within(drawer).getByRole('button', { name: 'Deprecate' }));
    const modal = await screen.findByRole('dialog', { name: 'Deprecate transaction?' });
    await userEvent.click(within(modal).getByRole('button', { name: 'Deprecate' }));
    expect(within(modal).getByText(/Give a reason/)).toBeInTheDocument();

    await userEvent.type(within(modal).getByRole('textbox', { name: /Reason/ }), 'Entered twice');
    await userEvent.click(within(modal).getByRole('button', { name: 'Deprecate' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Deprecate transaction?' })).not.toBeInTheDocument());
    expect(callsTo(fetchMock, 'POST', '/transactions/t1/deprecate')[0].body).toEqual({ reason: 'Entered twice' });
  });

  it('shows the change history to users who can read the audit log', async () => {
    mockTxns();
    renderApp(<TransactionsPage />, { profile: manager });
    const drawer = await openDrawer();
    expect(await within(drawer).findByText('Alice Smith: Espresso ×2, Croissant ×1 (9.50 USD)')).toBeInTheDocument();
    expect(within(drawer).getByText('Recorded by Cass Cashier')).toBeInTheDocument();
  });

  it('hides edit, deprecate and history without permission', async () => {
    const fetchMock = mockTxns();
    renderApp(<TransactionsPage />, { profile: cashier });
    const drawer = await openDrawer();
    expect(within(drawer).getByText('Espresso')).toBeInTheDocument();
    expect(within(drawer).queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
    expect(within(drawer).queryByRole('button', { name: 'Deprecate' })).not.toBeInTheDocument();
    expect(within(drawer).queryByText('History')).not.toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/audit')).toHaveLength(0);
  });
});
