import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Permission } from '../../api/types';
import { ALL_PERMISSIONS, CATALOG, makeRole, systemRoles } from '../../test/admin';
import { callsTo, makeProfile, mockFetch, page, renderApp } from '../../test/utils';
import RolesPage from './RolesPage';

const admin = makeProfile({ permissions: ALL_PERMISSIONS });
const senior = makeRole({ id: 'r-senior', name: 'Senior cashier', permissions: ['transactions:read', 'transactions:edit'], userCount: 1 });
const spare = makeRole({ id: 'r-spare', name: 'Spare', permissions: ['items:read'] });

function mockServer() {
  return mockFetch({
    'GET /roles': () => ({ status: 200, body: page([...systemRoles(), senior, spare]) }),
    'GET /permissions': () => ({ status: 200, body: CATALOG }),
    'POST /roles': (body) => ({ status: 201, body: makeRole({ id: 'r-new', ...(body as object) }) }),
    'DELETE /roles/r-spare': () => ({ status: 204 }),
  });
}

const row = async (name: string) => (await screen.findByText(name)).closest('tr') as HTMLElement;

describe('RolesPage', () => {
  it('shows system roles read-only and custom roles editable', async () => {
    mockServer();
    renderApp(<RolesPage />, { profile: admin });

    const cashier = await row('Cashier');
    expect(within(cashier).getByText('System')).toBeInTheDocument();
    expect(within(cashier).queryByRole('button', { name: 'Delete Cashier' })).not.toBeInTheDocument();
    await userEvent.click(within(cashier).getByRole('button', { name: 'View Cashier' }));
    const view = await screen.findByRole('dialog', { name: 'Cashier' });
    expect(await within(view).findByText(/System roles can't be changed/)).toBeInTheDocument();
    expect(within(view).getByRole('checkbox', { name: 'Record new transactions' })).toBeChecked();
    expect(within(view).getByRole('checkbox', { name: 'Record new transactions' })).toBeDisabled();
    expect(within(view).queryByRole('button', { name: 'Save changes' })).not.toBeInTheDocument();
    await userEvent.click(within(view).getByRole('button', { name: 'Close' }));

    // A role in use can't be deleted.
    const del = within(await row('Senior cashier')).getByRole('button', { name: 'Delete Senior cashier' });
    expect(del).toHaveAttribute('aria-disabled', 'true');
    expect(del).toHaveAccessibleDescription('Assigned to 1 user; remove it from them first.');
  });

  it('creates a role from the permission checklist', async () => {
    const fetchMock = mockServer();
    renderApp(<RolesPage />, { profile: admin });
    await userEvent.click(await screen.findByRole('button', { name: 'New role' }));
    const dialog = await screen.findByRole('dialog', { name: 'New role' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create role' }));
    expect(await within(dialog).findByText('Choose at least one permission')).toBeInTheDocument();

    await userEvent.type(within(dialog).getByLabelText(/^Name/), 'Stock keeper');
    await userEvent.click(await within(dialog).findByRole('checkbox', { name: 'View the item catalog' }));
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Create and edit items' }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create role' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(callsTo(fetchMock, 'POST', '/roles')[0].body).toEqual({
      name: 'Stock keeper',
      description: '',
      permissions: ['items:read', 'items:write'],
    });
  });

  it("can't grant permissions the caller lacks, and a copy drops them", async () => {
    mockServer();
    const roleManager = makeProfile({ permissions: ['roles:manage', 'users:read', 'items:read', 'transactions:read'] as Permission[] });
    renderApp(<RolesPage />, { profile: roleManager });

    // Senior cashier holds transactions:edit, which this user lacks.
    const edit = within(await row('Senior cashier')).getByRole('button', { name: 'Edit Senior cashier' });
    expect(edit).toHaveAttribute('aria-disabled', 'true');
    expect(edit).toHaveAccessibleDescription("It has permissions you don't hold.");
    await userEvent.click(edit);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await userEvent.click(within(await row('Senior cashier')).getByRole('button', { name: 'Duplicate Senior cashier' }));
    const dialog = await screen.findByRole('dialog', { name: 'Copy Senior cashier' });
    expect(within(dialog).getByLabelText(/^Name/)).toHaveValue('Senior cashier (copy)');
    expect(await within(dialog).findByRole('checkbox', { name: 'View transactions' })).toBeChecked();
    const lacking = within(dialog).getByRole('checkbox', { name: 'Edit past transactions' });
    expect(lacking).not.toBeChecked();
    expect(lacking).toBeDisabled();
  });

  it('deletes an unused role after confirming', async () => {
    const fetchMock = mockServer();
    renderApp(<RolesPage />, { profile: admin });
    await userEvent.click(within(await row('Spare')).getByRole('button', { name: 'Delete Spare' }));
    const confirm = await screen.findByRole('dialog', { name: 'Delete role?' });
    await userEvent.click(within(confirm).getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(callsTo(fetchMock, 'DELETE', '/roles/r-spare')).toHaveLength(1));
    expect(await screen.findByText('Deleted Spare')).toBeInTheDocument();
  });
});
