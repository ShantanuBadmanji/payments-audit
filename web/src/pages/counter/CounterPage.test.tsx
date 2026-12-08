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

    // Nothing is left to pay, so no payment method is asked for.
    expect(screen.queryByRole('button', { name: /Cash/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Complete, paid with credit' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).toEqual({
      customerId: 'c2',
      lines: [{ itemId: 'i1', quantity: 1 }],
      creditAmount: 300,
    });
  });

  it('takes the rest by the chosen method when credit covers part', async () => {
    const fetchMock = mockCounter(credit);
    renderApp(<CounterPage />, { profile: cashier });
    await pickAlice();
    await userEvent.click(await screen.findByRole('button', { name: 'Add Iced Latte' }));
    await userEvent.click(screen.getByRole('combobox', { name: 'Quantity of Iced Latte' }));
    await userEvent.click(await screen.findByRole('option', { name: '3' }));
    expect(await screen.findByText('−$10.00')).toBeInTheDocument();
    expect(screen.getByText('$3.50')).toBeInTheDocument(); // 13.50 - 10.00

    await userEvent.click(screen.getByRole('button', { name: 'UPI: complete the sale' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).toEqual({
      customerId: 'c2',
      lines: [{ itemId: 'i2', quantity: 3 }],
      creditAmount: 1000,
      paymentMethod: 'UPI',
    });
  });

  it('leaves the credit alone when unticked', async () => {
    const fetchMock = mockCounter(credit);
    renderApp(<CounterPage />, { profile: cashier });
    await pickAlice();
    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));
    await userEvent.click(await screen.findByRole('checkbox', { name: /Use Alice Smith's credit/ }));
    expect(screen.queryByText('Credit used')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'UPI: complete the sale' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).not.toHaveProperty('creditAmount');
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).toHaveProperty('paymentMethod', 'UPI');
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

    // One tap says how it was paid and records the sale.
    await userEvent.click(screen.getByRole('button', { name: 'Cash: complete the sale' }));
    await waitFor(() => expect(within(order).getByText('Tap items to add them.')).toBeInTheDocument());
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).toEqual({
      customerId: 'c2',
      lines: [
        { itemId: 'i1', quantity: 2 },
        { itemId: 'i2', quantity: 3 },
      ],
      paymentMethod: 'CASH',
    });
    // Ready for the next customer.
    expect(screen.getByRole('textbox', { name: 'Customer' })).toHaveValue('');
  });

  it('opens the add-customer form prefilled for a name not on file, then selects them', async () => {
    const fetchMock = mockCounter({
      'POST /customers': (body) => ({ status: 201, body: makeCustomer({ id: 'c9', ...(body as object) }) }),
    });
    renderApp(<CounterPage />, { profile: cashier });
    await userEvent.type(await screen.findByRole('textbox', { name: 'Customer' }), 'Zed Walker');
    await userEvent.click(await screen.findByRole('option', { name: 'Add “Zed Walker”' }));

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByRole('textbox', { name: /Name/ })).toHaveValue('Zed Walker');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add customer' }));

    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/customers')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/customers')[0].body).toMatchObject({ displayName: 'Zed Walker' });
    expect(await screen.findByText('Zed Walker')).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('needs a customer before the sale can be completed', async () => {
    mockCounter();
    renderApp(<CounterPage />, { profile: cashier });
    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));
    expect(screen.getByRole('button', { name: 'Cash: complete the sale' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'UPI: complete the sale' })).toBeDisabled();
    expect(screen.getByText('Choose a customer to complete the sale.')).toBeInTheDocument();
  });

  it('completes from the keyboard: Ctrl+Enter for cash, with Shift for UPI', async () => {
    const fetchMock = mockCounter();
    renderApp(<CounterPage />, { profile: cashier });
    await pickAlice();
    await userEvent.click(await screen.findByRole('button', { name: 'Add Espresso' }));
    await userEvent.keyboard('{Control>}{Shift>}{Enter}{/Shift}{/Control}');
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/transactions')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/transactions')[0].body).toHaveProperty('paymentMethod', 'UPI');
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
    await userEvent.click(screen.getByRole('button', { name: 'Cash: complete the sale' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('No longer available: Espresso');
  });
});
