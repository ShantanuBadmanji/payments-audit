import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { callsTo, makeItem, makeProfile, mockFetch, page, renderApp } from '../../test/utils';
import ItemsPage from './ItemsPage';

const espresso = makeItem();
const facets = { groups: [{ name: 'coffee', count: 1 }], tags: [{ name: 'hot', count: 1 }] };
const cashier = makeProfile({ permissions: ['items:read'] });
const manager = makeProfile({ permissions: ['items:read', 'items:write', 'items:delete'] });

function mockItems(extra: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    'GET /items': () => ({ status: 200, body: page([espresso]) }),
    'GET /items/facets': () => ({ status: 200, body: facets }),
    ...extra,
  });
}

describe('ItemsPage', () => {
  it('shows prices in the org currency and hides actions without permission', async () => {
    mockItems();
    renderApp(<ItemsPage />, { profile: cashier });
    const row = (await screen.findByText('Espresso')).closest('tr')!;
    expect(within(row).getByText('$3.00')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add item' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Edit Espresso' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Delete Espresso' })).not.toBeInTheDocument();
  });

  it('adds an item with the price in minor units and normalized group', async () => {
    const fetchMock = mockItems({
      'POST /items': (body) => ({ status: 201, body: makeItem({ id: 'i2', ...(body as object) }) }),
    });
    renderApp(<ItemsPage />, { profile: manager });
    await userEvent.click(await screen.findByRole('button', { name: 'Add item' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add item' });

    await userEvent.type(within(dialog).getByRole('textbox', { name: /Name/ }), 'Iced Latte');
    await userEvent.type(within(dialog).getByRole('textbox', { name: /Price/ }), '4.5');
    await userEvent.type(within(dialog).getByRole('combobox', { name: /Group/ }), 'Cold Drinks');
    expect(within(dialog).getByText('Saved as “cold-drinks”')).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add item' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(callsTo(fetchMock, 'POST', '/items')[0].body).toEqual({
      name: 'Iced Latte',
      price: 450,
      group: 'cold-drinks',
      tags: [],
    });
  });

  it('rejects a price with more decimals than the currency allows', async () => {
    const fetchMock = mockItems();
    renderApp(<ItemsPage />, { profile: manager });
    await userEvent.click(await screen.findByRole('button', { name: 'Add item' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add item' });
    await userEvent.type(within(dialog).getByRole('textbox', { name: /Name/ }), 'Tea');
    await userEvent.type(within(dialog).getByRole('textbox', { name: /Price/ }), '1.555');
    await userEvent.type(within(dialog).getByRole('combobox', { name: /Group/ }), 'tea');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add item' }));
    expect(await within(dialog).findByText(/up to 2 decimal places/)).toBeInTheDocument();
    expect(callsTo(fetchMock, 'POST', '/items')).toHaveLength(0);
  });

  it('shows the server error when an item name is taken', async () => {
    mockItems({
      'POST /items': () => ({
        status: 409,
        body: { error: 'an item with this name already exists', fields: { name: 'matches an existing item: Espresso' } },
      }),
    });
    renderApp(<ItemsPage />, { profile: manager });
    await userEvent.click(await screen.findByRole('button', { name: 'Add item' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add item' });
    await userEvent.type(within(dialog).getByRole('textbox', { name: /Name/ }), 'ESPRESSO');
    await userEvent.type(within(dialog).getByRole('textbox', { name: /Price/ }), '3');
    await userEvent.type(within(dialog).getByRole('combobox', { name: /Group/ }), 'coffee');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add item' }));
    expect(await within(dialog).findByText('Matches an existing item: Espresso')).toBeInTheDocument();
  });

  it('deletes an item after confirmation', async () => {
    let deleted = false;
    const fetchMock = mockItems({
      'GET /items': () => ({ status: 200, body: page(deleted ? [] : [espresso]) }),
      'DELETE /items/i1': () => {
        deleted = true;
        return { status: 204 };
      },
    });
    renderApp(<ItemsPage />, { profile: manager });
    await userEvent.click(await screen.findByRole('button', { name: 'Delete Espresso' }));
    const dialog = await screen.findByRole('dialog', { name: 'Delete item?' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));

    expect(await screen.findByText('No items yet.')).toBeInTheDocument();
    expect(callsTo(fetchMock, 'DELETE', '/items/i1')).toHaveLength(1);
  });
});
