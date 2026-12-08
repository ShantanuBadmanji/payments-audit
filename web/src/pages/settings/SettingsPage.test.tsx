import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { ALL_PERMISSIONS, CASHIER_PERMISSIONS, staff } from '../../test/admin';
import { callsTo, makeProfile, mockFetch, page, renderApp } from '../../test/utils';
import SettingsPage from './SettingsPage';

const org = makeProfile().org!;

function mockServer() {
  return mockFetch({
    'GET /org': () => ({ status: 200, body: org }),
    'GET /users': () => ({ status: 200, body: page(staff()) }),
    'PATCH /org': (body) => ({ status: 200, body: { ...org, ...(body as object), updatedAt: '2026-03-09T00:00:00Z' } }),
    'POST /org/transfer-ownership': () => ({ status: 200, body: { ...org, ownerId: 'u2' } }),
  });
}

describe('SettingsPage', () => {
  it('is read-only without org:update', async () => {
    mockServer();
    renderApp(<SettingsPage />, { profile: makeProfile({ permissions: CASHIER_PERMISSIONS }) });
    expect(await screen.findByLabelText(/^Name/)).toHaveAttribute('readonly');
    expect(screen.getByText('Only administrators can change these settings.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Save settings' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Transfer ownership/ })).not.toBeInTheDocument();
  });

  it('saves only what changed and warns before switching currency', async () => {
    const fetchMock = mockServer();
    renderApp(<SettingsPage />, { profile: makeProfile({ permissions: ALL_PERMISSIONS }) });

    const name = await screen.findByLabelText(/^Name/);
    expect(screen.getByRole('button', { name: 'Save settings' })).toBeDisabled();
    await userEvent.clear(name);
    await userEvent.type(name, 'Corner Café & Bakery');
    await userEvent.click(screen.getByRole('combobox', { name: 'Currency' }));
    await userEvent.click(await screen.findByRole('option', { name: /^EUR/ }));
    expect(screen.getByText('Switch from USD to EUR?')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Save settings' }));

    await waitFor(() => expect(callsTo(fetchMock, 'PATCH', '/org')).toHaveLength(1));
    expect(callsTo(fetchMock, 'PATCH', '/org')[0].body).toEqual({ name: 'Corner Café & Bakery', currency: 'EUR' });
    expect(await screen.findByText('Settings saved')).toBeInTheDocument();
  });

  it('lets the owner transfer ownership with their password', async () => {
    const fetchMock = mockServer();
    renderApp(<SettingsPage />, { profile: makeProfile({ permissions: ALL_PERMISSIONS, isOwner: true }) });

    expect(await screen.findByText('You')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Transfer ownership…' }));
    const dialog = await screen.findByRole('dialog', { name: /Transfer ownership of/ });
    await userEvent.click(within(dialog).getByRole('combobox', { name: 'New owner' }));
    // Disabled users and you aren't offered.
    expect(screen.queryByRole('option', { name: /Dan Gone/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('option', { name: /Cass Cashier/ })).not.toBeInTheDocument();
    await userEvent.click(await screen.findByRole('option', { name: /Bob Till/ }));
    await userEvent.type(within(dialog).getByLabelText(/^Your password/), 'supersecret1');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Transfer ownership' }));

    await waitFor(() => expect(callsTo(fetchMock, 'POST', '/org/transfer-ownership')).toHaveLength(1));
    expect(callsTo(fetchMock, 'POST', '/org/transfer-ownership')[0].body).toEqual({ newOwnerId: 'u2', password: 'supersecret1' });
    expect(await screen.findByText('Bob Till is now the owner.')).toBeInTheDocument();
  });
});
