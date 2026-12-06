import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { callsTo, makeLine, makeProfile, makeTransaction, mockFetch, page, renderApp } from '../../test/utils';
import ServingPage from './ServingPage';

const server = makeProfile({ permissions: ['transactions:read', 'transactions:serve'] });
const asked = {
  qty: 1,
  reason: 'out of stock',
  requestedAt: '2026-03-08T05:00:00Z',
  requestedBy: 'u1',
  requestedByName: 'Cass Cashier',
};

function orders() {
  return [
    makeTransaction({
      id: 't1',
      lineItems: [
        makeLine({ lineId: 'l1', name: 'Coffee', price: 500, quantity: 5, deliveredQty: 2 }),
        makeLine({ lineId: 'l2', name: 'Tea', price: 800, shortfall: asked }),
        makeLine({ lineId: 'l3', name: 'Croissant', fulfillmentStatus: 'FULFILLED', deliveredQty: 1 }),
      ],
    }),
    makeTransaction({
      id: 't2',
      customer: { id: 'c3', displayName: 'Bob Jones', slug: 'bob-jones' },
      lineItems: [makeLine({ lineId: 'l4', name: 'Muffin', quantity: 2, shortfallNote: 'More arrives at 3pm' })],
    }),
  ];
}

function mockServing(extra: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    'GET /transactions': (_, url) => {
      expect(url.searchParams.get('status')).toBe('PENDING');
      return { status: 200, body: page(orders()) };
    },
    ...extra,
  });
}

describe('ServingPage', () => {
  it('lists what is left to deliver, with progress, and nothing already done', async () => {
    mockServing();
    renderApp(<ServingPage />, { profile: server });
    const alice = await screen.findByRole('article', { name: 'Order for Alice Smith' });
    expect(within(alice).getByText('2 of 5 delivered, 3 to go')).toBeInTheDocument();
    expect(within(alice).getByText('1 to deliver')).toBeInTheDocument();
    expect(within(alice).queryByText('Croissant')).not.toBeInTheDocument();
  });

  it('delivers everything that is left in one tap', async () => {
    const fetchMock = mockServing({ 'POST /transactions/t1/lines/l1/deliver': () => ({ status: 200, body: orders()[0] }) });
    renderApp(<ServingPage />, { profile: server });
    await userEvent.click(await screen.findByRole('button', { name: 'Deliver all of Coffee for Alice Smith' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/deliver')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/deliver')[0].body).toEqual({ quantity: 3 });
  });

  it('records a partial delivery', async () => {
    const fetchMock = mockServing({ 'POST /transactions/t1/lines/l1/deliver': () => ({ status: 200, body: orders()[0] }) });
    renderApp(<ServingPage />, { profile: server });
    await userEvent.click(await screen.findByRole('button', { name: 'Deliver some of Coffee for Alice Smith' }));
    const dialog = await screen.findByRole('dialog', { name: 'Deliver Coffee' });
    expect(within(dialog).getByText(/3 of 5 still to hand over/)).toBeInTheDocument();
    // The counter's quick picker, limited to what is left.
    await userEvent.click(within(dialog).getByRole('combobox', { name: 'How many were delivered?' }));
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual(['1', '2', '3']);
    await userEvent.click(screen.getByRole('option', { name: '2' }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Record delivery' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/deliver')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/deliver')[0].body).toEqual({ quantity: 2 });
  });

  it('asks a cashier to close the rest, with a reason', async () => {
    const fetchMock = mockServing({ 'POST /transactions/t1/lines/l1/short': () => ({ status: 200, body: orders()[0] }) });
    renderApp(<ServingPage />, { profile: server });
    await userEvent.click(await screen.findByRole('button', { name: "Can't deliver the rest of Coffee for Alice Smith" }));
    const dialog = await screen.findByRole('dialog', { name: "Can't deliver the rest" });
    expect(within(dialog).getByText(/A cashier will decide/)).toBeInTheDocument();
    const send = within(dialog).getByRole('button', { name: 'Send request' });
    expect(send).toBeDisabled();
    await userEvent.click(within(dialog).getByRole('radio', { name: 'Out of stock' }));
    await userEvent.click(send);
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/short')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions/t1/lines/l1/short')[0].body).toEqual({ reason: 'Out of stock' });
  });

  it('shows an open request and lets it be withdrawn', async () => {
    const fetchMock = mockServing({ 'DELETE /transactions/t1/lines/l2/short': () => ({ status: 200, body: orders()[0] }) });
    renderApp(<ServingPage />, { profile: server });
    const alice = await screen.findByRole('article', { name: 'Order for Alice Smith' });
    expect(within(alice).getByText('Waiting for a cashier')).toBeInTheDocument();
    expect(within(alice).getByText(/You asked to close 1 as short: out of stock/)).toBeInTheDocument();
    // A line waiting for a decision can't be delivered meanwhile.
    expect(within(alice).queryByRole('button', { name: /Deliver all of Tea/ })).not.toBeInTheDocument();
    await userEvent.click(within(alice).getByRole('button', { name: 'Withdraw request for Tea for Alice Smith' }));
    await waitFor(() => expect(callsTo(fetchMock, 'DELETE', '/transactions/t1/lines/l2/short')).toHaveLength(1));
  });

  it("passes on the cashier's reason for saying no", async () => {
    mockServing();
    renderApp(<ServingPage />, { profile: server });
    const bob = await screen.findByRole('article', { name: 'Order for Bob Jones' });
    expect(within(bob).getByText('The cashier said no')).toBeInTheDocument();
    expect(within(bob).getByText('More arrives at 3pm')).toBeInTheDocument();
  });

  it('says when nothing is waiting', async () => {
    mockFetch({ 'GET /transactions': () => ({ status: 200, body: page([]) }) });
    renderApp(<ServingPage />, { profile: server });
    expect(await screen.findByText('Nothing waiting to be served.')).toBeInTheDocument();
  });
});
