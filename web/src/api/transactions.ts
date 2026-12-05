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

export const useDeprecateTransaction = () =>
  useTxnMutation(({ id, reason }: { id: string; reason: string }) =>
    api<Transaction>(`/transactions/${id}/deprecate`, { method: 'POST', body: { reason } }),
  );
