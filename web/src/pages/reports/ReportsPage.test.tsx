import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { addDays, todayIn } from '../../lib/dates';
import { makeCurrency, makeReport, paid } from '../../test/reports';
import { callsTo, makeProfile, mockFetch, renderApp } from '../../test/utils';
import ReportsPage from './ReportsPage';

const auditor = makeProfile({ permissions: ['reports:read'] });
const today = todayIn('Asia/Kolkata');

/** The report by item, the default breakdown. */
const itemReport = () =>
  makeReport({
    groupBy: 'item',
    currencies: [
      makeCurrency({
        groups: [
          { key: 'i1', name: 'Espresso', group: 'coffee', transactions: 1, quantity: 2, total: 600, fulfilled: 600, pending: 0, failed: 0, paidWith: paid({ UPI: 600 }) },
          { key: 'i2', name: 'Croissant', group: 'bakery', transactions: 1, quantity: 1, total: 350, fulfilled: 0, pending: 0, failed: 350, paidWith: paid({ CASH: 350 }) },
        ],
      }),
    ],
  });

describe('ReportsPage', () => {
  beforeEach(() => {
    URL.createObjectURL = vi.fn(() => 'blob:report');
    URL.revokeObjectURL = vi.fn();
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  });
  afterEach(() => vi.restoreAllMocks());

  it("shows today's report by item on arrival, with totals, status split and item table", async () => {
    const fetchMock = mockFetch({ 'GET /reports/range': () => ({ status: 200, body: itemReport() }) });
    renderApp(<ReportsPage />, { profile: auditor });

    const region = await screen.findByRole('region', { name: 'Totals by item, USD' });
    expect(screen.getByText('Total sales').parentElement).toHaveTextContent('$14.00');
    const url = callsTo(fetchMock, 'GET', '/reports/range')[0].url;
    expect([url.searchParams.get('startDate'), url.searchParams.get('endDate'), url.searchParams.get('groupBy')]).toEqual([
      today,
      today,
      'item',
    ]);
    expect(screen.getByRole('img', { name: /By status: Fulfilled \$6\.00 \(43%\), Pending \$4\.50 \(32%\), Failed \$3\.50 \(25%\)/ })).toBeInTheDocument();

    const rows = within(within(region).getByRole('table')).getAllByRole('row').map((r) => r.textContent);
    expect(rows[0]).toBe('ItemGroupTransactionsQuantityTotalFulfilledPendingFailed');
    expect(rows[1]).toBe('Espressocoffee12$6.00$6.00$0.00$0.00');
    expect(rows.at(-1)).toBe('All items24$14.00$6.00$4.50$3.50');
    expect(screen.getByRole('region', { name: 'Sales by item' })).toBeInTheDocument();
    // One day: no per-day chart.
    expect(screen.queryByRole('region', { name: 'Sales per day' })).not.toBeInTheDocument();
  });

  it('applies new dates and grouping only when Generate is pressed', async () => {
    const fetchMock = mockFetch({
      'GET /reports/range': (_, url) => ({
        status: 200,
        body:
          url.searchParams.get('groupBy') === 'tags'
            ? makeReport({
                groupBy: 'tags',
                start: addDays(today, -6),
                end: today,
                currencies: [
                  makeCurrency({
                    groups: [{ key: '', transactions: 1, quantity: 1, total: 350, fulfilled: 0, pending: 0, failed: 350, paidWith: paid({ UPI: 350 }) }],
                    days: Array.from({ length: 7 }, (_, i) => ({ date: addDays(today, i - 6), transactions: 0, total: 0 })),
                  }),
                ],
              })
            : itemReport(),
      }),
    });
    renderApp(<ReportsPage />, { profile: auditor });
    await screen.findByRole('region', { name: 'Totals by item, USD' });

    await userEvent.click(screen.getByRole('radio', { name: 'Tag' }));
    await userEvent.click(screen.getByRole('button', { name: /Dates/ }));
    await userEvent.click(await screen.findByRole('button', { name: 'Last 7 days' }));
    expect(callsTo(fetchMock, 'GET', '/reports/range')).toHaveLength(1);

    await userEvent.click(screen.getByRole('button', { name: 'Generate' }));
    expect(await screen.findByRole('region', { name: 'Totals by tag, USD' })).toBeInTheDocument();
    const url = callsTo(fetchMock, 'GET', '/reports/range')[1].url;
    expect([url.searchParams.get('startDate'), url.searchParams.get('endDate'), url.searchParams.get('groupBy')]).toEqual([
      addDays(today, -6),
      today,
      'tags',
    ]);
    expect(screen.getAllByText('Untagged').length).toBeGreaterThan(0);
    expect(screen.getByText(/rows can add up to more than the total/)).toBeInTheDocument();
    // Several days: sales per day appear too.
    expect(screen.getByRole('region', { name: 'Sales per day' })).toBeInTheDocument();
  });

  it('shows how customers paid, overall and per row', async () => {
    mockFetch({ 'GET /reports/range': () => ({ status: 200, body: makeReport() }) });
    renderApp(<ReportsPage />, { profile: auditor });
    const region = await screen.findByRole('region', { name: 'Totals by item group, USD' });
    expect(
      screen.getByRole('img', {
        name: 'Paid by: Cash $4.50 (32%, 1 order), UPI $8.50 (61%, 1 order), Customer credit $1.00 (7%, 1 order)',
      }),
    ).toBeInTheDocument();

    // The table switches its figures from fulfillment to payment.
    await userEvent.click(within(region).getByRole('radio', { name: 'Payment' }));
    const rows = within(within(region).getByRole('table')).getAllByRole('row').map((r) => r.textContent);
    expect(rows[0]).toBe('Item groupTransactionsQuantityTotalCashUPICustomer credit');
    expect(rows[1]).toBe('coffee23$10.50$4.50$5.37$0.63');
    expect(rows.at(-1)).toBe('All groups24$14.00$4.50$8.50$1.00');
    expect(within(region).getByText(/split across its items in proportion/)).toBeInTheDocument();
  });

  it('breaks the report down by item group', async () => {
    const fetchMock = mockFetch({
      'GET /reports/range': (_, url) => ({
        status: 200,
        body: url.searchParams.get('groupBy') === 'group' ? makeReport() : itemReport(),
      }),
    });
    renderApp(<ReportsPage />, { profile: auditor });
    await screen.findByRole('region', { name: 'Totals by item, USD' });
    await userEvent.click(screen.getByRole('radio', { name: 'Item group' }));
    await userEvent.click(screen.getByRole('button', { name: 'Generate' }));

    const region = await screen.findByRole('region', { name: 'Totals by item group, USD' });
    expect(callsTo(fetchMock, 'GET', '/reports/range')[1].url.searchParams.get('groupBy')).toBe('group');
    const rows = within(within(region).getByRole('table')).getAllByRole('row').map((r) => r.textContent);
    expect(rows[0]).toBe('Item groupTransactionsQuantityTotalFulfilledPendingFailed');
    expect(rows[1]).toBe('coffee23$10.50$6.00$4.50$0.00');
    expect(rows.at(-1)).toBe('All groups24$14.00$6.00$4.50$3.50');
  });

  it('exports the report on screen as a workbook', async () => {
    const fetchMock = mockFetch({
      'GET /reports/range': (_, url) =>
        url.searchParams.get('format') === 'xlsx' ? { status: 200, body: {} } : { status: 200, body: makeReport() },
    });
    renderApp(<ReportsPage />, { profile: auditor });
    await screen.findByRole('region', { name: 'Totals by item group, USD' });
    await userEvent.click(screen.getByRole('button', { name: 'Export to Excel' }));

    expect(await screen.findByText('Report downloaded')).toBeInTheDocument();
    const xlsx = callsTo(fetchMock, 'GET', '/reports/range').find((c) => c.url.searchParams.get('format') === 'xlsx')!;
    expect(xlsx.url.searchParams.get('startDate')).toBe(today);
    expect(HTMLAnchorElement.prototype.click).toHaveBeenCalled();
  });

  it('shows each currency separately', async () => {
    mockFetch({
      'GET /reports/range': () => ({
        status: 200,
        body: makeReport({ currencies: [makeCurrency(), makeCurrency({ currency: 'EUR', total: 250 })] }),
      }),
    });
    renderApp(<ReportsPage />, { profile: auditor });
    expect(await screen.findByRole('heading', { name: 'Sales in USD' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Sales in EUR' })).toBeInTheDocument();
    expect(screen.getAllByText('€2.50').length).toBeGreaterThan(0);
  });

  it('explains a report the server refuses', async () => {
    mockFetch({
      'GET /reports/range': () => ({
        status: 400,
        body: { error: 'validation failed', fields: { endDate: 'the range can cover at most 366 days' } },
      }),
    });
    renderApp(<ReportsPage />, { profile: auditor });
    expect(await screen.findByRole('alert')).toHaveTextContent('the range can cover at most 366 days');
    await waitFor(() => expect(screen.getByRole('button', { name: 'Export to Excel' })).toBeDisabled());
  });
});
