import type { Amounts, CurrencySummary, DashboardSummary, Report } from '../api/reports';

/** A payment split; omitted sources are zero. */
export function paid(p: Partial<Amounts['paidWith']> = {}): Amounts['paidWith'] {
  return { CASH: 0, UPI: 0, CREDIT: 0, NONE: 0, ...p };
}

export function makeCurrency(overrides: Partial<CurrencySummary> = {}): CurrencySummary {
  return {
    currency: 'USD',
    transactions: 2,
    quantity: 4,
    total: 1400,
    fulfilled: 600,
    pending: 450,
    failed: 350,
    paidWith: paid({ CASH: 450, UPI: 850, CREDIT: 100 }),
    payments: [
      { method: 'CASH', transactions: 1, amount: 450 },
      { method: 'UPI', transactions: 1, amount: 850 },
      { method: 'CREDIT', transactions: 1, amount: 100 },
    ],
    groups: [
      { key: 'coffee', transactions: 2, quantity: 3, total: 1050, fulfilled: 600, pending: 450, failed: 0, paidWith: paid({ CASH: 450, UPI: 537, CREDIT: 63 }) },
      { key: 'bakery', transactions: 1, quantity: 1, total: 350, fulfilled: 0, pending: 0, failed: 350, paidWith: paid({ UPI: 313, CREDIT: 37 }) },
    ],
    days: [{ date: '2026-03-08', transactions: 2, total: 1400 }],
    ...overrides,
  };
}

export function makeReport(overrides: Partial<Report> = {}): Report {
  return {
    start: '2026-03-08',
    end: '2026-03-08',
    timezone: 'Asia/Kolkata',
    groupBy: 'group',
    currencies: [makeCurrency()],
    generatedAt: '2026-03-08T10:00:00Z',
    ...overrides,
  };
}

export function makeDashboard(overrides: Partial<DashboardSummary> = {}): DashboardSummary {
  return {
    range: '7d',
    start: '2026-03-02',
    end: '2026-03-08',
    previousStart: '2026-02-23',
    previousEnd: '2026-03-01',
    timezone: 'Asia/Kolkata',
    groupBy: 'group',
    pendingOrders: 3,
    currencies: [
      {
        ...makeCurrency({
          total: 95000,
          transactions: 20,
          days: undefined,
          groups: [
            { key: 'coffee', transactions: 15, quantity: 30, total: 70000, fulfilled: 70000, pending: 0, failed: 0, paidWith: paid({ UPI: 70000 }) },
            { key: 'bakery', transactions: 8, quantity: 10, total: 25000, fulfilled: 25000, pending: 0, failed: 0, paidWith: paid({ CASH: 25000 }) },
          ],
          paidWith: paid({ CASH: 25000, UPI: 70000 }),
          payments: [
            { method: 'CASH', transactions: 8, amount: 25000 },
            { method: 'UPI', transactions: 14, amount: 70000 },
          ],
        }),
        previous: { transactions: 25, quantity: 40, total: 50000, fulfilled: 50000, pending: 0, failed: 0, paidWith: paid({ CASH: 50000 }) },
      },
    ],
    ...overrides,
  };
}
