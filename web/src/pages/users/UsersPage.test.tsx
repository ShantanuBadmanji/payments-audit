import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Permission } from '../../api/types';
import { ALL_PERMISSIONS, CASHIER_PERMISSIONS, makeRole, staff, systemRoles } from '../../test/admin';
import { callsTo, makeProfile, mockFetch, page, renderApp } from '../../test/utils';
import UsersPage from './UsersPage';

const admin = makeProfile({ permissions: ALL_PERMISSIONS });

function mockServer() {
  return mockFetch({
    'GET /users': () => ({ status: 200, body: page(staff()) }),
    'GET /roles': () => ({ status: 200, body: page(systemRoles()) }),
    'POST /users': (body) => ({ status: 201, body: { ...(body as object), id: 'u5', isOwner: false, disabled: false } }),
    'PATCH /users/u2': (body) => ({ status: 200, body: { ...staff()[2], ...(body as object) } }),
    'POST /users/u2/password': () => ({ status: 204 }),
  });
}

const row = async (name: string) => (await screen.findByText(name)).closest('tr') as HTMLElement;

describe('UsersPage', () => {
  it('lists active users with their roles, marking the owner and you', async () => {
    mockServer();
    renderApp(<UsersPage />, { profile: admin });

    expect(within(await row('Olive Owner')).getByText('Owner')).toBeInTheDocument();
    expect(within(await row('Cass Cashier')).getByText('You')).toBeInTheDocument();
    expect(within(await row('Bob Till')).getByText('Cashier')).toBeInTheDocument();
    expect(screen.queryByText('Dan Gone')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('radio', { name: 'Disabled (1)' }));
    expect(within(await row('Dan Gone')).getByText('Disabled')).toBeInTheDocument();
  });

  it('adds a user with a first password and roles', async () => {
    const fetchMock = mockServer();
    renderApp(<UsersPage />, { profile: admin });

    await userEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add user' });
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add user' }));
    expect(await within(dialog).findByText('Enter a valid email address')).toBeInTheDocument();
    expect(within(dialog).getByText('Use at least 10 characters')).toBeInTheDocument();

    await userEvent.type(within(dialog).getByLabelText(/^Name/), 'Nia New');
    await userEvent.type(within(dialog).getByLabelText(/^Email/), 'nia@example.com');
    await userEvent.type(within(dialog).getByLabelText(/^First password/), 'firstpass12');
    await userEvent.click(within(dialog).getByRole('checkbox', { name: /Cashier/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add user' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(callsTo(fetchMock, 'POST', '/users')[0].body).toEqual({
      displayName: 'Nia New',
      email: 'nia@example.com',
      password: 'firstpass12',
      roleIds: ['r-cashier'],
    });
    expect(await screen.findByText('Added Nia New')).toBeInTheDocument();
  });

  it('shows server field errors on the form', async () => {
    mockFetch({
      'GET /users': () => ({ status: 200, body: page(staff()) }),
      'GET /roles': () => ({ status: 200, body: page(systemRoles()) }),
      'POST /users': () => ({
        status: 409,
        body: { error: 'an account with this email already exists', fields: { email: 'is already used by another account' } },
      }),
    });
    renderApp(<UsersPage />, { profile: admin });
    await userEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const dialog = await screen.findByRole('dialog', { name: 'Add user' });
    await userEvent.type(within(dialog).getByLabelText(/^Name/), 'Bob Again');
    await userEvent.type(within(dialog).getByLabelText(/^Email/), 'bob@example.com');
    await userEvent.type(within(dialog).getByLabelText(/^First password/), 'firstpass12');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add user' }));
    expect(await within(dialog).findByText('Is already used by another account')).toBeInTheDocument();
  });

  it('changes roles and disables a user after confirming', async () => {
    const fetchMock = mockServer();
    renderApp(<UsersPage />, { profile: admin });

    await userEvent.click(within(await row('Bob Till')).getByRole('button', { name: 'Edit Bob Till' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Bob Till' });
    await userEvent.click(within(dialog).getByRole('checkbox', { name: /Admin/ }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(callsTo(fetchMock, 'PATCH', '/users/u2')).toHaveLength(1));
    expect(callsTo(fetchMock, 'PATCH', '/users/u2')[0].body).toEqual({ roleIds: ['r-cashier', 'r-admin'] });

    await userEvent.click(within(await row('Bob Till')).getByRole('button', { name: 'More actions for Bob Till' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Disable' }));
    const confirm = await screen.findByRole('dialog', { name: 'Disable Bob Till?' });
    await userEvent.click(within(confirm).getByRole('button', { name: 'Disable' }));
    await waitFor(() => expect(callsTo(fetchMock, 'PATCH', '/users/u2')).toHaveLength(2));
    expect(callsTo(fetchMock, 'PATCH', '/users/u2')[1].body).toEqual({ disabled: true });
  });

  it('resets a password', async () => {
    const fetchMock = mockServer();
    renderApp(<UsersPage />, { profile: admin });
    await userEvent.click(within(await row('Bob Till')).getByRole('button', { name: 'More actions for Bob Till' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Reset password' }));
    const dialog = await screen.findByRole('dialog', { name: 'Reset password for Bob Till' });
    await userEvent.type(within(dialog).getByLabelText(/^New password/), 'resetpass12');
    await userEvent.type(within(dialog).getByLabelText(/^Repeat new password/), 'resetpass13');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Reset password' }));
    expect(await within(dialog).findByText("The passwords don't match")).toBeInTheDocument();
    await userEvent.clear(within(dialog).getByLabelText(/^Repeat new password/));
    await userEvent.type(within(dialog).getByLabelText(/^Repeat new password/), 'resetpass12');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Reset password' }));
    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/users/u2/password')[0]?.body).toEqual({ password: 'resetpass12' }));
  });

  it("guards the owner, yourself and people who can do more than you", async () => {
    // A staff admin: manages users but holds only cashier permissions besides.
    const staffAdmin = makeProfile({ permissions: [...CASHIER_PERMISSIONS, 'users:read', 'users:manage'] as Permission[] });
    mockFetch({
      'GET /users': () => ({ status: 200, body: page(staff()) }),
      'GET /roles': () => ({ status: 200, body: page([...systemRoles(), makeRole({ id: 'r-x', name: 'Extra' })]) }),
    });
    renderApp(<UsersPage />, { profile: staffAdmin });

    // The owner and you have no access actions; you may still rename yourself.
    expect(within(await row('Olive Owner')).queryByRole('button', { name: /More actions/ })).not.toBeInTheDocument();
    expect(within(await row('Cass Cashier')).queryByRole('button', { name: /More actions/ })).not.toBeInTheDocument();
    await userEvent.click(within(await row('Cass Cashier')).getByRole('button', { name: 'Edit Cass Cashier' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Cass Cashier' });
    expect(within(dialog).getByLabelText(/^Name/)).toBeEnabled();
    expect(within(dialog).getByRole('checkbox', { name: /Cashier/ })).toBeDisabled();
    expect(within(dialog).getByText(/can't change your own roles/)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));

    // A cashier can be managed, but not given the Admin role.
    await userEvent.click(within(await row('Bob Till')).getByRole('button', { name: 'Edit Bob Till' }));
    const edit = await screen.findByRole('dialog', { name: 'Edit Bob Till' });
    expect(within(edit).getByRole('checkbox', { name: /Admin/ })).toBeDisabled();
    expect(within(edit).getByText("Has permissions you don't hold")).toBeInTheDocument();
    expect(within(edit).getByRole('checkbox', { name: /Extra/ })).toBeEnabled();
  });

  it('is read-only without users:manage', async () => {
    mockServer();
    renderApp(<UsersPage />, { profile: makeProfile({ permissions: ['users:read'] }) });
    expect(await screen.findByText('Bob Till')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add user' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Edit/ })).not.toBeInTheDocument();
  });
});
