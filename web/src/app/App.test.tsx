import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { makeProfile, mockFetch, renderApp } from '../test/utils';
import { App } from './App';

const cashier = makeProfile({
  permissions: [
    'org:read',
    'customers:read',
    'customers:create',
    'items:read',
    'transactions:read',
    'transactions:create',
    'transactions:fulfill',
  ],
});

describe('routing and access', () => {
  it('sends signed-out users to the login page', async () => {
    renderApp(<App />, { route: '/customers', profile: null });
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument();
  });

  it('shows only the sections the user may open', async () => {
    renderApp(<App />, { route: '/', profile: cashier });
    const nav = await screen.findByRole('navigation', { name: 'Main navigation' });
    for (const label of ['Counter', 'Transactions', 'Customers', 'Items']) {
      expect(within(nav).getByRole('link', { name: label })).toBeInTheDocument();
    }
    for (const label of ['Reports', 'Dashboard', 'Users', 'Roles', 'Activity log', 'Organizations']) {
      expect(within(nav).queryByRole('link', { name: label })).not.toBeInTheDocument();
    }
  });

  it('blocks direct navigation to a page without permission', async () => {
    renderApp(<App />, { route: '/reports', profile: cashier });
    expect(await screen.findByRole('heading', { name: /don't have access/i })).toBeInTheDocument();
  });

  it('lets permitted users into a section', async () => {
    mockFetch({ 'GET /customers': () => ({ status: 200, body: { items: [] } }) });
    renderApp(<App />, { route: '/customers', profile: cashier });
    expect(await screen.findByRole('heading', { name: 'Customers' })).toBeInTheDocument();
    expect(await screen.findByText('No customers yet.')).toBeInTheDocument();
  });

  it('opens the admin sections for permitted users', async () => {
    mockFetch({ 'GET /audit': () => ({ status: 200, body: { items: [] } }) });
    renderApp(<App />, { route: '/activity', profile: makeProfile({ permissions: ['audit:read'] }) });
    expect(await screen.findByRole('heading', { name: 'Activity log' })).toBeInTheDocument();
    expect(await screen.findByText('No activity yet.')).toBeInTheDocument();
  });

  it('keeps super admins out of tenant pages', async () => {
    const admin = makeProfile({ org: null, superAdmin: true, permissions: [] });
    renderApp(<App />, { route: '/', profile: admin });
    const nav = await screen.findByRole('navigation', { name: 'Main navigation' });
    expect(within(nav).getByRole('link', { name: 'Organizations' })).toBeInTheDocument();
    expect(within(nav).queryByRole('link', { name: 'Customers' })).not.toBeInTheDocument();
  });
});

describe('login', () => {
  it('validates before calling the API', async () => {
    const fetchMock = mockFetch({});
    renderApp(<App />, { route: '/login' });
    await userEvent.click(await screen.findByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText('Email is required')).toBeInTheDocument();
    expect(screen.getByText('Password is required')).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('shows the server error for bad credentials', async () => {
    mockFetch({ 'POST /auth/login': () => ({ status: 401, body: { error: 'invalid email or password' } }) });
    renderApp(<App />, { route: '/login' });
    await userEvent.type(await screen.findByLabelText(/Email/), 'cass@example.com');
    await userEvent.type(screen.getByLabelText(/Password/), 'wrongpassword');
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid email or password');
  });

  it('signs in and returns to the page the user wanted', async () => {
    mockFetch({
      'POST /auth/login': () => ({ status: 200, body: cashier }),
      'GET /customers': () => ({ status: 200, body: { items: [] } }),
    });
    renderApp(<App />, { route: '/customers' });
    await userEvent.type(await screen.findByLabelText(/Email/), 'cass@example.com');
    await userEvent.type(screen.getByLabelText(/Password/), 'correct-password');
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Customers' })).toBeInTheDocument());
  });
});

describe('account menu', () => {
  it('changes your own password', async () => {
    const fetchMock = mockFetch({
      'GET /customers': () => ({ status: 200, body: { items: [] } }),
      'POST /me/password': () => ({ status: 204 }),
    });
    renderApp(<App />, { route: '/customers', profile: cashier });
    await userEvent.click(await screen.findByRole('button', { name: 'Account menu' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Change password' }));
    const dialog = await screen.findByRole('dialog', { name: 'Change password' });
    await userEvent.type(within(dialog).getByLabelText(/^Current password/), 'oldpassword1');
    await userEvent.type(within(dialog).getByLabelText(/^New password/), 'newpassword1');
    await userEvent.type(within(dialog).getByLabelText(/^Repeat new password/), 'newpassword1');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Change password' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    const call = fetchMock.mock.calls.find(([u]) => String(u).endsWith('/me/password'));
    expect(JSON.parse(String(call?.[1]?.body))).toEqual({ currentPassword: 'oldpassword1', newPassword: 'newpassword1' });
    expect(await screen.findByText('Password changed')).toBeInTheDocument();
  });

  it('has no password change for platform admins', async () => {
    mockFetch({ 'GET /platform/orgs': () => ({ status: 200, body: { items: [] } }) });
    renderApp(<App />, { route: '/', profile: makeProfile({ org: null, superAdmin: true, permissions: [] }) });
    await userEvent.click(await screen.findByRole('button', { name: 'Account menu' }));
    expect(await screen.findByRole('menuitem', { name: 'Sign out' })).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: 'Change password' })).not.toBeInTheDocument();
  });
});

describe('sign out', () => {
  it('returns to the login page', async () => {
    const fetchMock = mockFetch({
      'POST /auth/logout': () => ({ status: 204 }),
      'GET /customers': () => ({ status: 200, body: { items: [] } }),
    });
    renderApp(<App />, { route: '/customers', profile: cashier });
    await userEvent.click(await screen.findByRole('button', { name: 'Account menu' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Sign out' }));
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/auth/logout', expect.objectContaining({ method: 'POST' }));
  });

  it("does not send the next user to a page they can't open", async () => {
    const manager = makeProfile({ permissions: ['org:read', 'users:read'] });
    mockFetch({
      'POST /auth/logout': () => ({ status: 204 }),
      'POST /auth/login': () => ({ status: 200, body: cashier }),
    });
    renderApp(<App />, { route: '/users', profile: manager });
    await userEvent.click(await screen.findByRole('button', { name: 'Account menu' }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Sign out' }));
    await userEvent.type(await screen.findByLabelText(/Email/), 'cass@example.com');
    await userEvent.type(screen.getByLabelText(/Password/), 'correct-password');
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByRole('heading', { name: /Welcome, Cass/ })).toBeInTheDocument();
  });
});

describe('signup', () => {
  it('maps server field errors onto the form', async () => {
    mockFetch({
      'POST /auth/signup': () => ({ status: 409, body: { error: 'an account with this email already exists' } }),
    });
    renderApp(<App />, { route: '/signup' });
    await userEvent.type(await screen.findByLabelText(/Business name/), 'Corner Café');
    await userEvent.type(screen.getByLabelText(/Your name/), 'Olivia');
    await userEvent.type(screen.getByLabelText(/^Email/), 'olivia@example.com');
    await userEvent.type(screen.getByLabelText(/^Password/), 'longenough1');
    await userEvent.click(screen.getByRole('button', { name: 'Create organization' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('already exists');
  });
});
