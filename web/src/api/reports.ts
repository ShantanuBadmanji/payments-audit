import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { api, download, query } from './client';

// Amounts are in minor units of their currency; the server never sums
// across currencies, and neither does the UI.

export type GroupBy = 'group' | 'tags';

export interface Amounts {
  /** Distinct transactions with at least one of the counted lines. */
  transactions: number;
  quantity: number;
  total: number;
  fulfilled: number;
  pending: number;
  failed: number;
}

/** One item group or tag; key "" means untagged lines. */
export interface GroupRow extends Amounts {
  key: string;
}

export interface DaySales {
  date: string;
  transactions: number;
  total: number;
}

export interface CurrencySummary extends Amounts {
  currency: string;
  groups: GroupRow[];
  days?: DaySales[];
}

export interface Report {
  start: string;
  end: string;
  timezone: string;
  groupBy: GroupBy;
  currencies: CurrencySummary[];
  generatedAt: string;
}

export interface ReportParams {
  /** YYYY-MM-DD in the org's timezone, inclusive. */
  start: string;
  end: string;
  groupBy: GroupBy;
}

export type DashboardRange = '7d' | '30d';

export interface DashboardCurrency extends CurrencySummary {
  previous: Amounts;
}

export interface DashboardSummary {
  range: DashboardRange;
  start: string;
  end: string;
  previousStart: string;
  previousEnd: string;
  timezone: string;
  groupBy: GroupBy;
  currencies: DashboardCurrency[];
  /** Transactions of any date with items still to hand over. */
  pendingOrders: number;
}

export interface DashboardChart {
  range: DashboardRange;
  start: string;
  end: string;
  timezone: string;
  series: { currency: string; days: DaySales[] }[];
}

const rangeQuery = (p: ReportParams) => query({ startDate: p.start, endDate: p.end, groupBy: p.groupBy });

export const reportKeys = {
  report: (p: ReportParams) => ['reports', p] as const,
  summary: (range: DashboardRange, groupBy: GroupBy) => ['dashboard', 'summary', range, groupBy] as const,
  chart: (range: DashboardRange) => ['dashboard', 'chart', range] as const,
};

/** The report for params; null waits until the user generates one. */
export function useReport(params: ReportParams | null) {
  return useQuery({
    queryKey: reportKeys.report(params ?? { start: '', end: '', groupBy: 'group' }),
    queryFn: ({ signal }) => api<Report>(`/reports/range${rangeQuery(params!)}`, { signal }),
    enabled: params !== null,
    placeholderData: keepPreviousData,
  });
}

/** Downloads the report's workbook; resolves to the saved file name. */
export function downloadReport(p: ReportParams): Promise<string> {
  return download(`/reports/range${query({ startDate: p.start, endDate: p.end, groupBy: p.groupBy, format: 'xlsx' })}`, 'report.xlsx');
}

export function useDashboardSummary(range: DashboardRange, groupBy: GroupBy) {
  return useQuery({
    queryKey: reportKeys.summary(range, groupBy),
    queryFn: ({ signal }) => api<DashboardSummary>(`/dashboard/summary${query({ range, groupBy })}`, { signal }),
    placeholderData: keepPreviousData,
  });
}

export function useDashboardChart(range: DashboardRange) {
  return useQuery({
    queryKey: reportKeys.chart(range),
    queryFn: ({ signal }) => api<DashboardChart>(`/dashboard/chart${query({ range })}`, { signal }),
    placeholderData: keepPreviousData,
  });
}
