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
    await userEvent.click(within(drawer).getByRole('button', { name: 'Save changes' }));
    expect(await within(drawer).findByRole('alert')).toHaveTextContent('Someone else changed this transaction');
    expect(within(drawer).getByRole('button', { name: 'Reload the latest version' })).toBeInTheDocument();
  });

  it('only lets a paid order grow when editing', async () => {
    mockTxns();
    renderApp(<TransactionsPage />, { profile: manager });
    const drawer = await openDrawer();
    await userEvent.click(within(drawer).getByRole('button', { name: 'Edit' }));
    // Saved lines can't be removed or reduced; the page says why.
    expect(within(drawer).queryByRole('button', { name: 'Remove Espresso' })).not.toBeInTheDocument();
    expect(within(drawer).getByText(/quantities can only go up/)).toBeInTheDocument();
    await userEvent.click(within(drawer).getByRole('combobox', { name: 'Quantity of Espresso' }));
    expect(screen.queryByRole('option', { name: '1' })).not.toBeInTheDocument();
    expect(await screen.findByRole('option', { name: '3' })).toBeInTheDocument();
  });

  it('shows delivery progress, short items and what was paid with credit', async () => {
    const credited = makeTransaction({
      creditApplied: 500,
      paymentMethod: 'UPI',
      lineItems: [
        makeLine({ lineId: 'l1', name: 'Coffee', price: 500, quantity: 5, fulfillmentStatus: 'FULFILLED', deliveredQty: 2, shortQty: 3 }),
        makeLine({ lineId: 'l2', name: 'Tea', price: 800, quantity: 4, deliveredQty: 1 }),
      ],
    });
    mockFetch({
      'GET /transactions': () => ({ status: 200, body: page([credited]) }),
      'GET /transactions/t1': () => ({ status: 200, body: credited }),
    });
    renderApp(<TransactionsPage />, { profile: cashier });
    const drawer = await openDrawer();
    expect(within(drawer).getByText('2 of 5 delivered, 3 closed as short')).toBeInTheDocument();
    expect(within(drawer).getByText('1 of 4 delivered')).toBeInTheDocument();
    // The sale total is what was sold; how it was paid follows it.
    expect(within(within(drawer).getByText('Paid with credit').closest('tr')!).getByText('$5.00')).toBeInTheDocument();
    expect(within(within(drawer).getByText('Paid by UPI').closest('tr')!).getByText('$52.00')).toBeInTheDocument();
    // The list says it in a few words.
    expect(screen.getByRole('cell', { name: 'UPI + credit' })).toBeInTheDocument();
  });

  it('filters by how orders were paid', async () => {
    const fetchMock = mockTxns();
    renderApp(<TransactionsPage />, { profile: cashier });
    expect(await screen.findByRole('cell', { name: 'Cash' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('combobox', { name: 'Paid by' }));
    await userEvent.click(await screen.findByRole('option', { name: 'UPI' }));
    await waitFor(() => expect(callsTo(fetchMock, 'GET', '/transactions').at(-1)!.url.searchParams.get('payment')).toBe('UPI'));
  });

  it('corrects how an order was paid', async () => {
    const fetchMock = mockTxns({
      'PATCH /transactions/t1': () => ({ status: 200, body: { ...txn, paymentMethod: 'UPI', version: 2 } }),
    });
    renderApp(<TransactionsPage />, { profile: manager });
    const drawer = await openDrawer();
    expect(within(drawer).getByText('Paid by Cash')).toBeInTheDocument();
    await userEvent.click(within(drawer).getByRole('button', { name: 'Edit' }));
    const paidBy = within(drawer).getByRole('radiogroup', { name: 'Paid by' });
    expect(within(paidBy).getByRole('radio', { name: 'Cash' })).toBeChecked();
    await userEvent.click(within(paidBy).getByRole('radio', { name: 'UPI' }));
    await userEvent.click(within(drawer).getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(callsTo(fetchMock, 'PATCH', '/transactions/t1')).toHaveLength(1));
    expect(callsTo(fetchMock, 'PATCH', '/transactions/t1')[0].body).toMatchObject({ version: 1, paymentMethod: 'UPI' });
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

  describe('fulfillment', () => {
    const fulfiller = makeProfile({ permissions: ['transactions:read', 'transactions:fulfill'] });
    const editor = makeProfile({ permissions: ['transactions:read', 'transactions:fulfill', 'transactions:edit'] });
    const serve = (t: typeof txn) => ({
      'GET /transactions': () => ({ status: 200, body: page([t]) }),
      'GET /transactions/t1': () => ({ status: 200, body: t }),
    });

    it('marks a pending line fulfilled from the drawer', async () => {
      let current = txn;
      const fetchMock = mockTxns({
        'GET /transactions/t1': () => ({ status: 200, body: current }),
        'PATCH /transactions/t1/fulfillment': () => {
          current = {
            ...txn,
            version: 2,
            lineItems: [{ ...txn.lineItems[0], fulfillmentStatus: 'FULFILLED' }, txn.lineItems[1]],
          };
          return { status: 200, body: current };
        },
      });
      renderApp(<TransactionsPage />, { profile: fulfiller });
      const drawer = await openDrawer();
      // Only one line is pending, so there is no "Mark all fulfilled".
      expect(within(drawer).queryByRole('button', { name: 'Mark all fulfilled' })).not.toBeInTheDocument();

      await userEvent.click(within(drawer).getByRole('button', { name: 'Mark Espresso fulfilled' }));
      await waitFor(() =>
        expect(within(drawer).queryByRole('button', { name: 'Mark Espresso fulfilled' })).not.toBeInTheDocument(),
      );
      expect(callsTo(fetchMock, 'PATCH', '/transactions/t1/fulfillment')[0].body).toEqual({
        lines: [{ lineId: 'l1', status: 'FULFILLED', from: 'PENDING' }],
      });
    });

    it('marks every pending line at once', async () => {
      const both = makeTransaction({
        lineItems: [makeLine({ lineId: 'l1', name: 'Espresso' }), makeLine({ lineId: 'l2', name: 'Croissant' })],
      });
      const fetchMock = mockTxns({
        ...serve(both),
        'PATCH /transactions/t1/fulfillment': () => ({ status: 200, body: both }),
      });
      renderApp(<TransactionsPage />, { profile: fulfiller });
      const drawer = await openDrawer();
      await userEvent.click(within(drawer).getByRole('button', { name: 'Mark all fulfilled' }));
      await waitFor(() => expect(callsTo(fetchMock, 'PATCH', '/transactions/t1/fulfillment')).toHaveLength(1));
      expect(callsTo(fetchMock, 'PATCH', '/transactions/t1/fulfillment')[0].body).toEqual({
        lines: [
          { lineId: 'l1', status: 'FULFILLED', from: 'PENDING' },
          { lineId: 'l2', status: 'FULFILLED', from: 'PENDING' },
        ],
      });
    });

    const settled = () => {
      const justNow = new Date(Date.now() - 30_000).toISOString();
      return makeTransaction({
        lineItems: [
          makeLine({ lineId: 'l1', name: 'Espresso', fulfillmentStatus: 'FULFILLED', updatedAt: justNow }),
          makeLine({ lineId: 'l2', name: 'Croissant', fulfillmentStatus: 'FAILED', updatedAt: '2026-03-08T04:30:00Z' }),
          makeLine({
            lineId: 'l3',
            name: 'Muffin',
            fulfillmentStatus: 'FULFILLED',
            updatedAt: justNow,
            updatedBy: 'u9',
            updatedByName: 'Otto Other',
          }),
        ],
      });
    };

    it('lets staff change only their own step, and only within the undo window', async () => {
      const t = settled();
      const fetchMock = mockTxns({
        ...serve(t),
        'PATCH /transactions/t1/fulfillment': () => ({ status: 200, body: t }),
      });
      renderApp(<TransactionsPage />, { profile: fulfiller });
      const drawer = await openDrawer();
      expect(within(drawer).getByText(/^Otto Other, /)).toBeInTheDocument();
      expect(within(drawer).queryByRole('button', { name: 'Change status of Croissant' })).not.toBeInTheDocument();
      expect(within(drawer).queryByRole('button', { name: 'Change status of Muffin' })).not.toBeInTheDocument();

      await userEvent.click(within(drawer).getByRole('button', { name: 'Change status of Espresso' }));
      await userEvent.click(await screen.findByRole('menuitem', { name: 'Back to pending' }));
      await waitFor(() => expect(callsTo(fetchMock, 'PATCH', '/transactions/t1/fulfillment')).toHaveLength(1));
      expect(callsTo(fetchMock, 'PATCH', '/transactions/t1/fulfillment')[0].body).toEqual({
        lines: [{ lineId: 'l1', status: 'PENDING', from: 'FULFILLED' }],
      });
    });

    it('lets editors correct any line', async () => {
      mockTxns(serve(settled()));
      renderApp(<TransactionsPage />, { profile: editor });
      const drawer = await openDrawer();
      for (const name of ['Espresso', 'Croissant', 'Muffin']) {
        expect(within(drawer).getByRole('button', { name: `Change status of ${name}` })).toBeInTheDocument();
      }
    });

    it('offers no fulfillment actions on deprecated transactions or without permission', async () => {
      mockTxns(serve({ ...txn, deprecated: true, deprecatedReason: 'duplicate' }));
      const { unmount } = renderApp(<TransactionsPage />, { profile: editor });
      await userEvent.click(await screen.findByRole('switch', { name: 'Show deprecated' }));
      let drawer = await openDrawer();
      expect(within(drawer).getByText('duplicate')).toBeInTheDocument();
      expect(within(drawer).queryByRole('button', { name: 'Mark Espresso fulfilled' })).not.toBeInTheDocument();
      unmount();

      mockTxns();
      renderApp(<TransactionsPage />, { profile: cashier });
      drawer = await openDrawer();
      expect(within(drawer).getByText('Espresso')).toBeInTheDocument();
      expect(within(drawer).queryByRole('button', { name: 'Mark Espresso fulfilled' })).not.toBeInTheDocument();
    });
  });
});
