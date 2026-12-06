import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { LineStatusChange } from '../../api/transactions';
import type { Transaction } from '../../api/types';
import { callsTo, makeLine, makeProfile, makeTransaction, mockFetch, page, renderApp } from '../../test/utils';
import CounterPage from './CounterPage';

const cashier = makeProfile({
  permissions: ['transactions:create', 'transactions:fulfill', 'customers:read', 'items:read'],
});

function queue() {
  return [
    makeTransaction({
      id: 't1',
      lineItems: [
        makeLine({ lineId: 'l1', name: 'Espresso', quantity: 2 }),
        makeLine({ lineId: 'l2', name: 'Croissant', fulfillmentStatus: 'FULFILLED' }),
      ],
    }),
    makeTransaction({
      id: 't2',
      customer: { id: 'c3', displayName: 'Bob Jones', slug: 'bob-jones' },
      lineItems: [makeLine({ lineId: 'l3', name: 'Muffin' }), makeLine({ lineId: 'l4', name: 'Tea' })],
    }),
  ];
}

/** A server whose fulfillment endpoint really changes what the queue returns. */
function mockServer(pending: Transaction[] = queue()) {
  let txns = pending;
  const fulfil = (id: string) => (body: unknown) => {
    const { lines } = body as { lines: LineStatusChange[] };
    const t = txns.find((x) => x.id === id)!;
    const next = {
      ...t,
      version: t.version + 1,
      lineItems: t.lineItems.map((l) => {
        const c = lines.find((x) => x.lineId === l.lineId);
        return c ? { ...l, fulfillmentStatus: c.status } : l;
      }),
    };
    txns = txns.map((x) => (x.id === id ? next : x));
    return { status: 200, body: next };
  };
  return mockFetch({
    'GET /items': () => ({ status: 200, body: page([]) }),
    'GET /transactions': (_, url) => {
      expect(url.searchParams.get('status')).toBe('PENDING');
      expect(url.searchParams.get('order')).toBe('oldest');
      return {
        status: 200,
        body: page(txns.filter((t) => t.lineItems.some((l) => l.fulfillmentStatus === 'PENDING'))),
      };
    },
    'PATCH /transactions/t1/fulfillment': fulfil('t1'),
    'PATCH /transactions/t2/fulfillment': fulfil('t2'),
  });
}

describe('PendingPanel', () => {
  it('lists orders with items still to hand over, oldest first, showing only pending items', async () => {
    mockServer();
    renderApp(<CounterPage />, { profile: cashier });

    const panel = await screen.findByRole('region', { name: 'Pending orders' });
    const orders = await within(panel).findAllByRole('article');
    expect(orders.map((o) => o.getAttribute('aria-label'))).toEqual(['Order for Alice Smith', 'Order for Bob Jones']);
    expect(orders[0]).toHaveTextContent('Espresso ×2');
    expect(orders[0]).not.toHaveTextContent('Croissant');
    expect(orders[0]).toHaveTextContent('1 of 2 items done');
  });

  it('fulfills a line, drops the finished order and offers an undo', async () => {
    const fetchMock = mockServer();
    renderApp(<CounterPage />, { profile: cashier });

    await userEvent.click(await screen.findByRole('button', { name: 'Mark Espresso fulfilled for Alice Smith' }));
    await waitFor(() =>
      expect(screen.queryByRole('article', { name: 'Order for Alice Smith' })).not.toBeInTheDocument(),
    );
    expect(callsTo(fetchMock, 'PATCH', '/transactions/t1/fulfillment')[0].body).toEqual({
      lines: [{ lineId: 'l1', status: 'FULFILLED', from: 'PENDING' }],
    });
    expect(screen.getByText('Espresso ×2 · Alice Smith')).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }));
    expect(await screen.findByRole('article', { name: 'Order for Alice Smith' })).toBeInTheDocument();
    expect(callsTo(fetchMock, 'PATCH', '/transactions/t1/fulfillment')[1].body).toEqual({
      lines: [{ lineId: 'l1', status: 'PENDING', from: 'FULFILLED' }],
    });
  });

  it('marks every pending item of an order fulfilled at once', async () => {
    const fetchMock = mockServer();
    renderApp(<CounterPage />, { profile: cashier });

    await userEvent.click(await screen.findByRole('button', { name: 'Mark all fulfilled for Bob Jones' }));
    await waitFor(() => expect(callsTo(fetchMock, 'PATCH', '/transactions/t2/fulfillment')).toHaveLength(1));
    expect(callsTo(fetchMock, 'PATCH', '/transactions/t2/fulfillment')[0].body).toEqual({
      lines: [
        { lineId: 'l3', status: 'FULFILLED', from: 'PENDING' },
        { lineId: 'l4', status: 'FULFILLED', from: 'PENDING' },
      ],
    });
    expect(await screen.findByText('2 items · Bob Jones')).toBeInTheDocument();
  });

  it('explains a change the server refuses', async () => {
    mockFetch({
      'GET /items': () => ({ status: 200, body: page([]) }),
      'GET /transactions': () => ({ status: 200, body: page(queue()) }),
      'PATCH /transactions/t2/fulfillment': () => ({
        status: 409,
        body: {
          error: 'some items were updated by someone else; check them and try again',
          fields: { 'lines[0].from': 'Muffin is now FAILED (by Otto)' },
        },
      }),
    });
    renderApp(<CounterPage />, { profile: cashier });

    await userEvent.click(await screen.findByRole('button', { name: 'Mark Muffin failed for Bob Jones' }));
    expect(await screen.findByText('Muffin is now FAILED (by Otto)')).toBeInTheDocument();
  });

  it('says when nothing is waiting', async () => {
    mockServer([]);
    renderApp(<CounterPage />, { profile: cashier });
    expect(await screen.findByText(/Nothing waiting/)).toBeInTheDocument();
  });

  it('is not shown to staff who cannot fulfill orders', async () => {
    const fetchMock = mockServer();
    renderApp(<CounterPage />, { profile: makeProfile({ permissions: ['transactions:create', 'items:read'] }) });
    expect(await screen.findByRole('region', { name: 'Current order' })).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Pending orders' })).not.toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/transactions')).toHaveLength(0);
  });
});
