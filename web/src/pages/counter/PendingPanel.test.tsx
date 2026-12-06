import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { LineStatusChange } from '../../api/transactions';
import type { Transaction } from '../../api/types';
import { addDays, todayIn } from '../../lib/dates';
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

function forgotten() {
  return makeTransaction({
    id: 't0',
    customer: { id: 'c4', displayName: 'Old Order', slug: 'old-order' },
    createdAt: '2026-01-02T09:00:00Z',
    lineItems: [makeLine({ lineId: 'l0', name: 'Scone' })],
  });
}

/**
 * A server whose fulfillment endpoint really changes what the queue returns.
 * `older` orders are from earlier days: a queue with a start date leaves them
 * out, and the count of orders up to an end date reports them.
 */
function mockServer(pending: Transaction[] = queue(), older: Transaction[] = []) {
  let txns = [...older, ...pending];
  const olderIds = new Set(older.map((t) => t.id));
  const isPending = (t: Transaction) => t.lineItems.some((l) => l.fulfillmentStatus === 'PENDING');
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
      const dated = url.searchParams.has('start');
      return { status: 200, body: page(txns.filter((t) => isPending(t) && !(dated && olderIds.has(t.id)))) };
    },
    'GET /transactions/count': (_, url) => {
      expect(url.searchParams.get('status')).toBe('PENDING');
      expect(url.searchParams.get('end')).not.toBeNull();
      return { status: 200, body: { count: txns.filter((t) => isPending(t) && olderIds.has(t.id)).length } };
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

    await userEvent.click(await screen.findByRole('button', { name: 'Mark Muffin fulfilled for Bob Jones' }));
    expect(await screen.findByText('Muffin is now FAILED (by Otto)')).toBeInTheDocument();
  });

  it('says when nothing is waiting', async () => {
    mockServer([]);
    renderApp(<CounterPage />, { profile: cashier });
    expect(await screen.findByText(/Nothing waiting from today/)).toBeInTheDocument();
    expect(screen.queryByText(/earlier days/)).not.toBeInTheDocument();
  });

  it("shows today's orders by default and counts the ones left from earlier days", async () => {
    const fetchMock = mockServer(queue(), [forgotten()]);
    renderApp(<CounterPage />, { profile: cashier });

    const panel = await screen.findByRole('region', { name: 'Pending orders' });
    expect(within(panel).getByRole('radio', { name: 'Today' })).toBeChecked();
    expect(await within(panel).findAllByRole('article')).toHaveLength(2);
    const today = todayIn('Asia/Kolkata');
    expect(callsTo(fetchMock, 'GET', '/transactions')[0].url.searchParams.get('start')).toBe(today);
    expect(await within(panel).findByText(/1 order from earlier days still pending/)).toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/transactions/count')[0].url.searchParams.get('end')).toBe(addDays(today, -1));

    await userEvent.click(within(panel).getByRole('button', { name: 'Show all' }));
    expect(await within(panel).findByRole('article', { name: 'Order for Old Order' })).toBeInTheDocument();
    expect(within(panel).getByRole('radio', { name: 'All' })).toBeChecked();
    expect(within(panel).queryByText(/earlier days/)).not.toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/transactions').at(-1)!.url.searchParams.has('start')).toBe(false);
    expect(localStorage.getItem('pams.pendingScope')).toBe('"all"');
  });

  it('widens the queue to the last 7 days', async () => {
    const fetchMock = mockServer();
    renderApp(<CounterPage />, { profile: cashier });

    const panel = await screen.findByRole('region', { name: 'Pending orders' });
    await within(panel).findAllByRole('article');
    await userEvent.click(within(panel).getByRole('radio', { name: '7 days' }));
    const today = todayIn('Asia/Kolkata');
    await waitFor(() =>
      expect(callsTo(fetchMock, 'GET', '/transactions').at(-1)!.url.searchParams.get('start')).toBe(addDays(today, -6)),
    );
    await waitFor(() =>
      expect(callsTo(fetchMock, 'GET', '/transactions/count').at(-1)!.url.searchParams.get('end')).toBe(addDays(today, -7)),
    );
  });

  it('remembers the chosen scope on this device', async () => {
    localStorage.setItem('pams.pendingScope', '"all"');
    const fetchMock = mockServer(queue(), [forgotten()]);
    renderApp(<CounterPage />, { profile: cashier });

    const panel = await screen.findByRole('region', { name: 'Pending orders' });
    expect(await within(panel).findAllByRole('article')).toHaveLength(3);
    expect(within(panel).getByRole('radio', { name: 'All' })).toBeChecked();
    expect(callsTo(fetchMock, 'GET', '/transactions')[0].url.searchParams.has('start')).toBe(false);
    expect(callsTo(fetchMock, 'GET', '/transactions/count')).toHaveLength(0);
  });

  it('is not shown to staff who cannot fulfill orders', async () => {
    const fetchMock = mockServer();
    renderApp(<CounterPage />, { profile: makeProfile({ permissions: ['transactions:create', 'items:read'] }) });
    expect(await screen.findByRole('region', { name: 'Current order' })).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Pending orders' })).not.toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/transactions')).toHaveLength(0);
  });
});
