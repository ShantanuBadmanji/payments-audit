import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import {
  callsTo,
  makeCustomer,
  makeItem,
  makeProfile,
  makeTransaction,
  mockFetch,
  page,
  renderApp,
} from '../../test/utils';
import CounterPage from './CounterPage';

const cashier = makeProfile({
  permissions: ['transactions:create', 'customers:read', 'customers:create', 'items:read'],
});
const espresso = makeItem();
const latte = makeItem({ id: 'i2', name: 'Iced Latte', slug: 'iced-latte', price: 450, group: 'cold-drinks', tags: ['iced'] });
const alice = makeCustomer({
  id: 'c2',
  displayName: 'Alice Smith',
  slug: 'alice-smith',
  associations: [{ id: 'c1', displayName: 'Bob Smith', slug: 'bob-smith' }],
});

function mockCounter(extra: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    'GET /items': () => ({ status: 200, body: page([espresso, latte]) }),
    'GET /customers': (_, url) => ({
      status: 200,
      body: page(url.searchParams.get('search')?.startsWith('ali') ? [alice] : []),
    }),
    'POST /transactions': () => ({ status: 201, body: makeTransaction({ total: 1950 }) }),
    ...extra,
  });
}

async function pickAlice() {
  await userEvent.type(await screen.findByRole('textbox', { name: 'Customer' }), 'ali');
  await userEvent.click(await screen.findByRole('option', { name: /Alice Smith/ }));
}

describe('CounterPage credit', () => {
  const credit = { 'GET /customers/c2/credit': () => ({ status: 200, body: { balance: 1000, entries: page([]) } }) };

  it('pays with the customer\'s credit and shows the breakdown', async () => {
    const fetchMock = mockCounter(credit);
    renderApp(<CounterPage />, { profile: cashier });
    await pickAlice();
    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));

    const use = await screen.findByRole('checkbox', { name: /Use Alice Smith's credit/ });
    expect(use).toBeChecked();
    expect(screen.getByText('$10.00 available')).toBeInTheDocument();
    // $3.00 is covered in full by the credit.
    expect(screen.getByText('Subtotal')).toBeInTheDocument();
    expect(screen.getByText('−$3.00')).toBeInTheDocument();
    expect(screen.getByText('To pay')).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Complete sale' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).toEqual({
      customerId: 'c2',
      lines: [{ itemId: 'i1', quantity: 1 }],
      creditAmount: 300,
    });
  });

  it('leaves the credit alone when unticked', async () => {
    const fetchMock = mockCounter(credit);
    renderApp(<CounterPage />, { profile: cashier });
    await pickAlice();
    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));
    await userEvent.click(await screen.findByRole('checkbox', { name: /Use Alice Smith's credit/ }));
    expect(screen.queryByText('Credit used')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Complete sale' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).not.toHaveProperty('creditAmount');
  });

  it('offers nothing when the customer has no credit', async () => {
    mockCounter({ 'GET /customers/c2/credit': () => ({ status: 200, body: { balance: 0, entries: page([]) } }) });
    renderApp(<CounterPage />, { profile: cashier });
    await pickAlice();
    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));
    await screen.findByText('Total');
    expect(screen.queryByRole('checkbox', { name: /credit/ })).not.toBeInTheDocument();
  });
});

describe('CounterPage', () => {
  it('records a sale from customer search, item taps and a quantity pick', async () => {
    const fetchMock = mockCounter();
    renderApp(<CounterPage />, { profile: cashier });

    await userEvent.type(await screen.findByRole('textbox', { name: 'Customer' }), 'ali');
    const option = await screen.findByRole('option', { name: /Alice Smith/ });
    expect(option).toHaveTextContent('assoc of Bob Smith');
    await userEvent.click(option);
    expect(screen.getByRole('button', { name: 'Change' })).toBeInTheDocument();

    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));
    await userEvent.click(screen.getByRole('button', { name: 'Add Espresso' }));
    await userEvent.click(screen.getByRole('button', { name: 'Add Iced Latte' }));
    await userEvent.click(screen.getByRole('combobox', { name: 'Quantity of Iced Latte' }));
    await userEvent.click(await screen.findByRole('option', { name: '3' }));

    const order = screen.getByRole('region', { name: 'Current order' });
    expect(within(order).getByText('$19.50')).toBeInTheDocument(); // 2 × 3.00 + 3 × 4.50

    await userEvent.click(screen.getByRole('button', { name: 'Complete sale' }));
    await waitFor(() => expect(within(order).getByText('Tap items to add them.')).toBeInTheDocument());
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).toEqual({
      customerId: 'c2',
      lines: [
        { itemId: 'i1', quantity: 2 },
        { itemId: 'i2', quantity: 3 },
      ],
    });
    // Ready for the next customer.
    expect(screen.getByRole('textbox', { name: 'Customer' })).toHaveValue('');
  });

  it('quick-adds a customer who is not on file', async () => {
    const fetchMock = mockCounter({
      'POST /customers': (body) => ({ status: 201, body: makeCustomer({ id: 'c9', ...(body as object) }) }),
    });
    renderApp(<CounterPage />, { profile: cashier });
    await userEvent.type(await screen.findByRole('textbox', { name: 'Customer' }), 'Zed Walker');
    await userEvent.click(await screen.findByRole('option', { name: 'Add “Zed Walker”' }));

    expect(await screen.findByText('Zed Walker')).toBeInTheDocument();
    expect(callsTo(fetchMock, 'POST', '/customers')[0].body).toEqual({ displayName: 'Zed Walker' });
  });

  it('needs a customer before the sale can be completed', async () => {
    mockCounter();
    renderApp(<CounterPage />, { profile: cashier });
    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));
    expect(screen.getByRole('button', { name: 'Complete sale' })).toBeDisabled();
    expect(screen.getByText('Choose a customer to complete the sale.')).toBeInTheDocument();
  });

  it('adds the first matching item on Enter and filters by group', async () => {
    mockCounter();
    renderApp(<CounterPage />, { profile: cashier });
    await userEvent.type(await screen.findByRole('textbox', { name: 'Search items' }), 'ice lat{Enter}');
    expect(within(screen.getByRole('region', { name: 'Current order' })).getByText('Iced Latte')).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Search items' })).toHaveValue('');

    await userEvent.click(screen.getByRole('radio', { name: 'coffee' }));
    expect(screen.getByRole('button', { name: 'Add Espresso' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add Iced Latte' })).not.toBeInTheDocument();
  });

  it('names an item that was deleted since the catalog loaded', async () => {
    mockCounter({
      'POST /transactions': () => ({
        status: 400,
        body: { error: 'validation failed', fields: { 'lines[0].itemId': 'item not found' } },
      }),
    });
    renderApp(<CounterPage />, { profile: cashier });
    await pickAlice();
    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));
    await userEvent.click(screen.getByRole('button', { name: 'Complete sale' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('No longer available: Espresso');
  });
});
