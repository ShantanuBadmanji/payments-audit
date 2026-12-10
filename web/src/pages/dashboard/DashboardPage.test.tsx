import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { makeDashboard } from '../../test/reports';
import { callsTo, makeProfile, mockFetch, renderApp } from '../../test/utils';
import DashboardPage from './DashboardPage';

const manager = makeProfile({ permissions: ['dashboard:read', 'reports:read'] });
const days = (n: number) =>
  Array.from({ length: n }, (_, i) => ({ date: `2026-03-${String(i + 1).padStart(2, '0')}`, transactions: 1, total: 100 }));

function mockDashboard(summary = makeDashboard()) {
  return mockFetch({
    'GET /dashboard/summary': () => ({ status: 200, body: summary }),
    'GET /dashboard/chart': (_, url) => {
      const n = url.searchParams.get('range') === '30d' ? 30 : 7;
      return { status: 200, body: { range: `${n}d`, start: '', end: '', timezone: 'Asia/Kolkata', series: [{ currency: 'USD', days: days(n) }] } };
    },
  });
}

describe('DashboardPage', () => {
  it('shows headline figures compared with the previous period', async () => {
    mockDashboard();
    renderApp(<DashboardPage />, { profile: manager });

    expect(await screen.findByText('$950.00')).toBeInTheDocument();
    expect(screen.getByText('Up 90%')).toBeInTheDocument(); // sales 950 vs 500
    expect(screen.getByText('Down 20%')).toBeInTheDocument(); // 20 vs 25 transactions
    expect(screen.getAllByText('vs previous 7 days')).toHaveLength(3);
    expect(screen.getByText('Pending orders').closest('div')).toHaveTextContent('3');
    expect(screen.getByRole('link', { name: 'Reports' })).toHaveAttribute('href', '/reports');
  });

  it('refetches everything for the chosen period', async () => {
    const fetchMock = mockDashboard();
    renderApp(<DashboardPage />, { profile: manager });
    await screen.findByText('$950.00');
    await userEvent.click(screen.getByRole('radio', { name: 'Last 30 days' }));
    expect(await screen.findAllByText('vs previous 30 days')).toHaveLength(3);
    expect(callsTo(fetchMock, 'GET', '/dashboard/summary').at(-1)!.url.searchParams.get('range')).toBe('30d');
    expect(callsTo(fetchMock, 'GET', '/dashboard/chart').at(-1)!.url.searchParams.get('range')).toBe('30d');
  });

  it('compares today with yesterday up to the same time, without a per-day chart', async () => {
    const today = makeDashboard({
      range: 'today',
      start: '2026-03-08',
      end: '2026-03-08',
      previousStart: '2026-03-07',
      previousEnd: '2026-03-07',
      previousUntil: '2026-03-07T09:00:00Z', // 14:30 in Kolkata
    });
    const fetchMock = mockFetch({
      'GET /dashboard/summary': (_, url) => ({ status: 200, body: url.searchParams.get('range') === 'today' ? today : makeDashboard() }),
      'GET /dashboard/chart': () => ({ status: 200, body: { range: '7d', start: '', end: '', timezone: 'Asia/Kolkata', series: [{ currency: 'USD', days: days(7) }] } }),
    });
    renderApp(<DashboardPage />, { profile: manager });
    await screen.findByText('$950.00');
    await userEvent.click(screen.getByRole('radio', { name: 'Today' }));

    expect(await screen.findAllByText('vs same time yesterday')).toHaveLength(3);
    expect(screen.getByText(/compared with .* up to (2:30|14:30)/)).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Sales per day' })).not.toBeInTheDocument();
    expect(screen.getByRole('region', { name: /Sales by/ })).toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/dashboard/chart').map((c) => c.url.searchParams.get('range'))).not.toContain('today');
  });

  it('offers every chart as a table', async () => {
    mockDashboard();
    renderApp(<DashboardPage />, { profile: manager });
    const card = await screen.findByRole('region', { name: 'Sales by item group' });
    await userEvent.click(within(card).getByRole('radio', { name: 'Table' }));
    const rows = within(card).getAllByRole('row').map((r) => r.textContent);
    expect(rows).toEqual(['Item groupTransactionsSalesShare', 'coffee15$700.0074%', 'bakery8$250.0026%']);

    const perDay = screen.getByRole('region', { name: 'Sales per day' });
    await userEvent.click(within(perDay).getByRole('radio', { name: 'Table' }));
    expect(within(perDay).getAllByRole('row')).toHaveLength(1 + 7);
  });

  it('shows how customers paid and breaks sales down by item unless asked otherwise', async () => {
    const fetchMock = mockDashboard();
    renderApp(<DashboardPage />, { profile: manager });
    const payments = await screen.findByRole('region', { name: 'How customers paid' });
    expect(within(payments).getByRole('img', { name: 'Paid by: Cash $250.00 (26%, 8 orders), UPI $700.00 (74%, 14 orders)' })).toBeInTheDocument();
    expect(callsTo(fetchMock, 'GET', '/dashboard/summary')[0].url.searchParams.get('groupBy')).toBe('item');

    await userEvent.click(screen.getByRole('radio', { name: 'Item group' }));
    await waitFor(() => expect(callsTo(fetchMock, 'GET', '/dashboard/summary').at(-1)!.url.searchParams.get('groupBy')).toBe('group'));
  });

  it('says so when there are no sales yet', async () => {
    mockDashboard(makeDashboard({ currencies: [], pendingOrders: 0 }));
    renderApp(<DashboardPage />, { profile: manager });
    expect(await screen.findByText('None yet')).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Sales per day' })).toBeInTheDocument();
  });
});
