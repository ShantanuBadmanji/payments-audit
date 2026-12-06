import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, query } from './client';
import type { AuditEntry, FulfillmentStatus, Page, Transaction } from './types';

export interface TransactionFilter {
  /** YYYY-MM-DD in the org's timezone, inclusive. */
  start: string;
  end: string;
  status: '' | FulfillmentStatus;
  deprecated: '' | 'include' | 'only';
}

export interface NewTransaction {
  customerId: string;
  lines: { itemId: string; quantity: number }[];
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
  /** The complete new list; existing lines left out are removed. */
  lines?: LineEdit[];
}

export const txnKeys = {
  all: ['transactions'] as const,
  list: (f: TransactionFilter) => ['transactions', 'list', f] as const,
  detail: (id: string) => ['transactions', 'detail', id] as const,
  pending: ['transactions', 'pending'] as const,
};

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
 * Polls while the page is visible (the spec's alternative to change streams).
 */
export function usePendingQueue(enabled = true) {
  return useQuery({
    queryKey: txnKeys.pending,
    queryFn: ({ signal }) =>
      api<Page<Transaction>>(`/transactions${query({ status: 'PENDING', order: 'oldest', limit: 50 })}`, { signal }),
    enabled,
    refetchInterval: PENDING_POLL_MS,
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
      // Update the pending queue in place so a finished order leaves it at
      // once; the refetch below then confirms it.
      qc.setQueryData<Page<Transaction>>(txnKeys.pending, (q) =>
        q && { ...q, items: q.items.flatMap((x) => (x.id !== t.id ? [x] : hasPendingLines(t) ? [t] : [])) },
      );
      void qc.invalidateQueries({ queryKey: txnKeys.all });
      void qc.invalidateQueries({ queryKey: auditKeys.all });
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

export const useDeprecateTransaction = () =>
  useTxnMutation(({ id, reason }: { id: string; reason: string }) =>
    api<Transaction>(`/transactions/${id}/deprecate`, { method: 'POST', body: { reason } }),
  );
