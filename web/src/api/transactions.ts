import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, query } from './client';
import { creditKeys } from './credit';
import { customerKeys } from './customers';
import type { AuditEntry, FulfillmentStatus, Page, PaymentMethod, Transaction } from './types';

export interface TransactionFilter {
  /** YYYY-MM-DD in the org's timezone, inclusive. */
  start: string;
  end: string;
  status: '' | FulfillmentStatus;
  deprecated: '' | 'include' | 'only';
  /** Paid this way, or (CREDIT) partly or wholly with customer credit. */
  payment: '' | PaymentMethod | 'CREDIT';
}

export interface NewTransaction {
  customerId: string;
  lines: { itemId: string; quantity: number }[];
  /** Customer credit (minor units) to pay part of the total with. */
  creditAmount?: number;
  /** How the customer paid the rest; required unless credit covers everything. */
  paymentMethod?: PaymentMethod;
}

/** An existing line (lineId) or a new one (itemId). */
export type LineEdit = { lineId: string; quantity: number } | { itemId: string; quantity: number };

/** Sets one line's status. `from` is the status on screen: if the line has
 * moved on since, the server refuses (409) instead of overwriting it. */
export interface LineStatusChange {
  lineId: string;
  status: FulfillmentStatus;
  from?: FulfillmentStatus;
}

/** How long anyone may change their own fulfillment step (server: UndoWindow). */
export const UNDO_WINDOW_MS = 2 * 60_000;
/** How often the counter's pending queue refreshes. */
export const PENDING_POLL_MS = 15_000;

export interface TransactionEdit {
  version: number;
  customerId?: string;
  /** The complete new list. An order only grows: quantities can go up and items can be added, never down. */
  lines?: LineEdit[];
  /** Corrects how the customer paid; required when an order paid entirely with credit gets something to pay. */
  paymentMethod?: PaymentMethod;
}

export const txnKeys = {
  all: ['transactions'] as const,
  list: (f: TransactionFilter) => ['transactions', 'list', f] as const,
  detail: (id: string) => ['transactions', 'detail', id] as const,
  /** Prefix of every pending-queue scope. */
  pending: ['transactions', 'pending'] as const,
  pendingQueue: (start: string | null) => ['transactions', 'pending', start ?? 'any'] as const,
  count: (f: TransactionCountFilter) => ['transactions', 'count', f] as const,
  shortfalls: ['transactions', 'shortfalls'] as const,
};

export interface TransactionCountFilter {
  status?: FulfillmentStatus;
  shortfall?: 'open';
  /** YYYY-MM-DD in the org's timezone, inclusive. */
  start?: string;
  end?: string;
}

export const auditKeys = {
  all: ['audit'] as const,
  entity: (entity: string, id: string) => ['audit', entity, id] as const,
};

export function useTransactionList(f: TransactionFilter) {
  return useInfiniteQuery({
    queryKey: txnKeys.list(f),
    queryFn: ({ pageParam, signal }) =>
      api<Page<Transaction>>(`/transactions${query({ ...f, after: pageParam })}`, { signal }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
    placeholderData: keepPreviousData,
  });
}

/** One transaction; `initial` (e.g. the list row) shows while it loads. */
export function useTransaction(id: string | null, initial?: Transaction) {
  return useQuery({
    queryKey: txnKeys.detail(id ?? ''),
    queryFn: ({ signal }) => api<Transaction>(`/transactions/${id}`, { signal }),
    enabled: id !== null,
    placeholderData: initial,
  });
}

export const hasPendingLines = (t: Transaction) =>
  !t.deprecated && t.lineItems.some((l) => l.fulfillmentStatus === 'PENDING');

/**
 * Transactions with pending lines, oldest first: the counter's work queue.
 * `start` (YYYY-MM-DD in the org's timezone) leaves out older orders; null
 * shows every date. Polls while the page is visible (the spec's alternative
 * to change streams).
 */
export function usePendingQueue(start: string | null, enabled = true) {
  return useQuery({
    queryKey: txnKeys.pendingQueue(start),
    queryFn: ({ signal }) =>
      api<Page<Transaction>>(
        `/transactions${query({ status: 'PENDING', order: 'oldest', start: start ?? undefined, limit: 50 })}`,
        { signal },
      ),
    enabled,
    refetchInterval: PENDING_POLL_MS,
    placeholderData: keepPreviousData,
  });
}

/**
 * Orders with an open request to close an item as short, oldest first: the
 * cashier's list of decisions to make.
 */
export function useShortfallQueue(enabled = true) {
  return useQuery({
    queryKey: txnKeys.shortfalls,
    queryFn: ({ signal }) =>
      api<Page<Transaction>>(`/transactions${query({ shortfall: 'open', order: 'oldest', limit: 50 })}`, { signal }),
    enabled,
    refetchInterval: PENDING_POLL_MS,
  });
}

/** How many transactions match f, across every page. */
export function useTransactionCount(f: TransactionCountFilter, enabled = true) {
  return useQuery({
    queryKey: txnKeys.count(f),
    queryFn: ({ signal }) => api<{ count: number }>(`/transactions/count${query({ ...f })}`, { signal }),
    enabled,
    refetchInterval: PENDING_POLL_MS,
    select: (r) => r.count,
  });
}

export function useAuditTrail(entity: string, id: string, enabled: boolean) {
  return useQuery({
    queryKey: auditKeys.entity(entity, id),
    queryFn: ({ signal }) => api<Page<AuditEntry>>(`/audit${query({ entity, entityId: id, limit: 100 })}`, { signal }),
    enabled,
  });
}

function useTxnMutation<V>(fn: (v: V) => Promise<Transaction>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (t) => {
      qc.setQueryData(txnKeys.detail(t.id), t);
      // Update the pending queues in place so a finished order leaves them
      // at once; the refetch below then confirms it.
      qc.setQueriesData<Page<Transaction>>({ queryKey: txnKeys.pending }, (q) =>
        q && { ...q, items: q.items.flatMap((x) => (x.id !== t.id ? [x] : hasPendingLines(t) ? [t] : [])) },
      );
      void qc.invalidateQueries({ queryKey: txnKeys.all });
      void qc.invalidateQueries({ queryKey: auditKeys.all });
      // Sales, closing items as short and removing orders all move credit.
      void qc.invalidateQueries({ queryKey: creditKeys.all });
      void qc.invalidateQueries({ queryKey: customerKeys.all });
    },
  });
}

export const useCreateTransaction = () =>
  useTxnMutation((t: NewTransaction) => api<Transaction>('/transactions', { method: 'POST', body: t }));

export const useUpdateTransaction = () =>
  useTxnMutation(({ id, edit }: { id: string; edit: TransactionEdit }) =>
    api<Transaction>(`/transactions/${id}`, { method: 'PATCH', body: edit }),
  );

export const useSetFulfillment = () =>
  useTxnMutation(({ id, lines }: { id: string; lines: LineStatusChange[] }) =>
    api<Transaction>(`/transactions/${id}/fulfillment`, { method: 'PATCH', body: { lines } }),
  );

const lineUrl = (id: string, lineId: string) => `/transactions/${id}/lines/${lineId}`;

export const useDeliver = () =>
  useTxnMutation(({ id, lineId, quantity }: { id: string; lineId: string; quantity: number }) =>
    api<Transaction>(`${lineUrl(id, lineId)}/deliver`, { method: 'POST', body: { quantity } }),
  );

/** A cashier's request closes the line at once; anyone else's waits for one. */
export const useRequestShort = () =>
  useTxnMutation(({ id, lineId, reason }: { id: string; lineId: string; reason: string }) =>
    api<Transaction>(`${lineUrl(id, lineId)}/short`, { method: 'POST', body: { reason } }),
  );

export const useWithdrawShort = () =>
  useTxnMutation(({ id, lineId }: { id: string; lineId: string }) =>
    api<Transaction>(`${lineUrl(id, lineId)}/short`, { method: 'DELETE' }),
  );

export const useSettleShort = () =>
  useTxnMutation(({ id, lineId, decision, note }: { id: string; lineId: string; decision: 'approve' | 'reject'; note?: string }) =>
    api<Transaction>(`${lineUrl(id, lineId)}/settle`, { method: 'POST', body: { decision, note } }),
  );

export const useDeprecateTransaction = () =>
  useTxnMutation(({ id, reason }: { id: string; reason: string }) =>
    api<Transaction>(`/transactions/${id}/deprecate`, { method: 'POST', body: { reason } }),
  );
