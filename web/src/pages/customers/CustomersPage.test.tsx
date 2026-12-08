import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { callsTo, makeCustomer, makeProfile, mockFetch, page, renderApp } from '../../test/utils';
import CustomersPage from './CustomersPage';

const bob = makeCustomer();
const alice = makeCustomer({
  id: 'c2',
  displayName: 'Alice Smith',
  slug: 'alice-smith',
  tags: ['vip'],
  associations: [{ id: 'c1', displayName: 'Bob Smith', slug: 'bob-smith' }],
});
const carol = makeCustomer({ id: 'c3', displayName: 'Carol Jones', slug: 'carol-jones' });

const cashier = makeProfile({ permissions: ['customers:read', 'customers:create'] });
const manager = makeProfile({ permissions: ['customers:read', 'customers:create', 'customers:update'] });

describe('CustomersPage credit', () => {
  const owing = makeCustomer({ id: 'c9', displayName: 'Dana Credit', slug: 'dana-credit', creditBalance: 1500 });
  const view = {
    balance: 1500,
    entries: page([
      { id: 'e1', customerId: 'c9', kind: 'shortfall', amount: 1500, balance: 1500, reason: 'out of stock', createdAt: '2026-03-08T04:30:00Z', createdByName: 'Cass Cashier' },
    ]),
  };

  it('shows each balance and the history behind it', async () => {
    mockFetch({
      'GET /customers': () => ({ status: 200, body: page([owing, bob]) }),
      'GET /customers/c9/credit': () => ({ status: 200, body: view }),
    });
    renderApp(<CustomersPage />, { profile: cashier });
    expect(within((await screen.findByText('Bob Smith')).closest('tr')!).getByText('None')).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('button', { name: 'Credit for Dana Credit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Credit for Dana Credit' });
    expect(await within(dialog).findByText('Items not delivered')).toBeInTheDocument();
    expect(within(dialog).getByText(/out of stock · Cass Cashier/)).toBeInTheDocument();
    // Without customers:credit there is no way to change it by hand.
    expect(within(dialog).queryByRole('form', { name: 'Adjust credit' })).not.toBeInTheDocument();
  });

  it('adjusts a balance with a reason', async () => {
    const fetchMock = mockFetch({
      'GET /customers': () => ({ status: 200, body: page([owing]) }),
      'GET /customers/c9/credit': () => ({ status: 200, body: view }),
      'POST /customers/c9/credit': () => ({ status: 200, body: { ...view, balance: 1000 } }),
    });
    renderApp(<CustomersPage />, { profile: makeProfile({ permissions: ['customers:read', 'customers:credit'] }) });
    await userEvent.click(await screen.findByRole('button', { name: 'Credit for Dana Credit' }));
    const dialog = await screen.findByRole('dialog', { name: 'Credit for Dana Credit' });
    const save = within(dialog).getByRole('button', { name: 'Save adjustment' });
    expect(save).toBeDisabled();
    await userEvent.click(within(dialog).getByRole('radio', { name: 'Take back' }));
    await userEvent.type(within(dialog).getByLabelText('Amount'), '5');
    await userEvent.type(within(dialog).getByLabelText(/^Reason/), 'paid back in cash');
    await userEvent.click(save);
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/customers/c9/credit')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/customers/c9/credit')[0].body).toEqual({ amount: -500, reason: 'paid back in cash' });
  });
});

describe('CustomersPage', () => {
  it('lists customers with association hints and gates actions by permission', async () => {
    mockFetch({ 'GET /customers': () => ({ status: 200, body: page([alice, bob]) }) });
    renderApp(<CustomersPage />, { profile: cashier });

    const row = (await screen.findByText('Alice Smith')).closest('tr')!;
    expect(within(row).getByText('assoc of Bob Smith')).toBeInTheDocument();
    expect(within(row).getByText('vip')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Add customer' })).toBeInTheDocument();
    // Cashiers can add customers but not edit them.
    expect(screen.queryByRole('button', { name: 'Edit Alice Smith' })).not.toBeInTheDocument();
  });

  it('searches on the server as the user types', async () => {
    const fetchMock = mockFetch({
      'GET /customers': (_, url) => ({
        status: 200,
        body: page(url.searchParams.get('search') === 'ali' ? [alice] : [alice, bob]),
      }),
    });
    renderApp(<CustomersPage />, { profile: cashier });
    await screen.findByText('Bob Smith');

    await userEvent.type(screen.getByRole('textbox', { name: 'Search customers' }), 'ali');
    await waitFor(() => expect(screen.queryByText('Bob Smith')).not.toBeInTheDocument());
    expect(callsTo(fetchMock, 'GET', '/customers').at(-1)?.url.searchParams.get('search')).toBe('ali');
  });

  it('fills the slug from the name and offers a free slug after a conflict', async () => {
    let attempts = 0;
    const fetchMock = mockFetch({
      'GET /customers': () => ({ status: 200, body: page([bob]) }),
      'POST /customers': (body) =>
        ++attempts === 1
          ? {
              status: 409,
              body: {
                error: 'this slug is already in use',
                fields: { slug: 'is already used by Bob Smith' },
                details: { suggestion: 'bob-smith-2' },
              },
            }
          : { status: 201, body: makeCustomer({ id: 'c9', ...(body as object) }) },
    });
    renderApp(<CustomersPage />, { profile: cashier });
    await userEvent.click(await screen.findByRole('button', { name: 'Add customer' }));

    const dialog = await screen.findByRole('dialog', { name: 'Add customer' });
    await userEvent.type(within(dialog).getByRole('textbox', { name: /Name/ }), 'Bob  Smith');
    const slug = within(dialog).getByRole('textbox', { name: /Slug/ });
    expect(slug).toHaveValue('bob-smith');

    await userEvent.click(within(dialog).getByRole('button', { name: 'Add customer' }));
    expect(await within(dialog).findByText('Is already used by Bob Smith')).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Use bob-smith-2' }));
    expect(slug).toHaveValue('bob-smith-2');

    await userEvent.click(within(dialog).getByRole('button', { name: 'Add customer' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(callsTo(fetchMock, 'POST', '/customers').map((c) => c.body)).toEqual([
      { displayName: 'Bob  Smith', slug: 'bob-smith', tags: [], associationIds: [] },
      { displayName: 'Bob  Smith', slug: 'bob-smith-2', tags: [], associationIds: [] },
    ]);
  });

  it('edits associations through the customer picker', async () => {
    const fetchMock = mockFetch({
      'GET /customers': (_, url) => ({
        status: 200,
        body: page(url.searchParams.get('search') === 'car' ? [carol] : [alice, bob]),
      }),
      'PATCH /customers/c2': (body) => ({ status: 200, body: { ...alice, ...(body as object) } }),
    });
    renderApp(<CustomersPage />, { profile: manager });
    await userEvent.click(await screen.findByRole('button', { name: 'Edit Alice Smith' }));

    const dialog = await screen.findByRole('dialog', { name: 'Edit Alice Smith' });
    const picker = within(dialog).getByRole('combobox', { name: /Associated with/ });
    await userEvent.type(picker, 'car');
    await userEvent.click(await screen.findByRole('option', { name: /Carol Jones/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save changes' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(callsTo(fetchMock, 'PATCH', '/customers/c2')[0].body).toEqual({
      displayName: 'Alice Smith',
      slug: 'alice-smith',
      tags: ['vip'],
      associationIds: ['c1', 'c3'],
    });
  });
});
