import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { callsTo, makeLine, makeProfile, makeTransaction, mockFetch, page, renderApp } from '../../test/utils';
import { PendingPanel } from './PendingPanel';
import { ShortfallQueue } from './ShortfallQueue';

const cashier = makeProfile({
  permissions: ['transactions:read', 'transactions:fulfill', 'transactions:serve', 'transactions:settle'],
});

const request = {
  qty: 3,
  reason: 'supplier short',
  requestedAt: '2026-03-08T05:00:00Z',
  requestedBy: 'u9',
  requestedByName: 'Sam Server',
};

const asked = () =>
  makeTransaction({
    id: 't1',
    lineItems: [makeLine({ lineId: 'l1', name: 'Coffee', price: 500, quantity: 5, deliveredQty: 2, shortfall: request })],
  });

describe('ShortfallQueue', () => {
  it('approves a request, crediting the customer', async () => {
    const fetchMock = mockFetch({
      'GET /transactions': () => ({ status: 200, body: page([asked()]) }),
      'POST /transactions/t1/lines/l1/settle': () => ({ status: 200, body: asked() }),
    });
    renderApp(<ShortfallQueue />, { profile: cashier });
    const card = await screen.findByRole('article', { name: 'Shortfall for Alice Smith' });
    expect(within(card).getByText('Coffee ×3 of 5 not delivered ($15.00)')).toBeInTheDocument();
    expect(within(card).getByText(/supplier short/)).toBeInTheDocument();
    expect(within(card).getByText(/Sam Server/)).toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/transactions')[0].url.searchParams.get('shortfall')).toBe('open');

    await userEvent.click(within(card).getByRole('button', { name: 'Approve closing Coffee for Alice Smith' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/settle')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/settle')[0].body).toEqual({ decision: 'approve' });
    expect(await screen.findByText('$15.00 credited to Alice Smith')).toBeInTheDocument();
  });

  it('rejects a request only with a reason', async () => {
    const fetchMock = mockFetch({
      'GET /transactions': () => ({ status: 200, body: page([asked()]) }),
      'POST /transactions/t1/lines/l1/settle': () => ({ status: 200, body: asked() }),
    });
    renderApp(<ShortfallQueue />, { profile: cashier });
    await userEvent.click(await screen.findByRole('button', { name: 'Reject closing Coffee for Alice Smith' }));
    const dialog = await screen.findByRole('dialog', { name: 'Reject the request' });
    const reject = within(dialog).getByRole('button', { name: 'Reject' });
    expect(reject).toBeDisabled();
    await userEvent.type(within(dialog).getByLabelText(/^Reason/), 'more stock at 3pm');
    await userEvent.click(reject);
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/settle')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/settle')[0].body).toEqual({
      decision: 'reject',
      note: 'more stock at 3pm',
    });
  });

  it('shows nothing when nothing waits', async () => {
    const fetchMock = mockFetch({ 'GET /transactions': () => ({ status: 200, body: page([]) }) });
    renderApp(<ShortfallQueue />, { profile: cashier });
    await waitFor(() => expect(callsTo(fetchMock, 'GET', '/transactions')).toHaveLength(1));
    expect(screen.queryByRole('region')).not.toBeInTheDocument();
  });
});

describe('PendingPanel close as short', () => {
  const pending = () =>
    makeTransaction({
      id: 't1',
      lineItems: [
        makeLine({ lineId: 'l1', name: 'Coffee', price: 500, quantity: 5, deliveredQty: 2 }),
        makeLine({ lineId: 'l2', name: 'Tea', price: 800, shortfall: request }),
      ],
    });

  it("shows partial progress and a request that's waiting", async () => {
    mockFetch({ 'GET /transactions': () => ({ status: 200, body: page([pending()]) }), 'GET /transactions/count': () => ({ status: 200, body: { count: 0 } }) });
    renderApp(<PendingPanel onOpen={() => {}} />, { profile: cashier });
    const order = await screen.findByRole('article', { name: 'Order for Alice Smith' });
    expect(within(order).getByText('(2 delivered)')).toBeInTheDocument();
    expect(within(order).getByText('Close requested')).toBeInTheDocument();
    expect(within(order).queryByRole('button', { name: /Tea/ })).not.toBeInTheDocument();
  });

  it('closes the rest at once for a cashier, after asking why', async () => {
    const fetchMock = mockFetch({
      'GET /transactions': () => ({ status: 200, body: page([pending()]) }),
      'GET /transactions/count': () => ({ status: 200, body: { count: 0 } }),
      'POST /transactions/t1/lines/l1/short': () => ({ status: 200, body: pending() }),
    });
    renderApp(<PendingPanel onOpen={() => {}} />, { profile: cashier });
    await userEvent.click(await screen.findByRole('button', { name: "Can't deliver Coffee for Alice Smith" }));
    const dialog = await screen.findByRole('dialog', { name: 'Close the rest as short' });
    // 3 left at $5.00.
    expect(within(dialog).getByText(/\$15\.00 will be credited to Alice Smith/)).toBeInTheDocument();
    const close = within(dialog).getByRole('button', { name: 'Close as short' });
    expect(close).toBeDisabled();
    await userEvent.click(within(dialog).getByRole('radio', { name: 'Customer left' }));
    await userEvent.click(close);
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/short')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/short')[0].body).toEqual({ reason: 'Customer left' });
    expect(callsTo(fetchMock, 'PATCH', '/transactions/t1/fulfillment')).toHaveLength(0);
  });
});
