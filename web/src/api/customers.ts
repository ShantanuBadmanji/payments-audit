import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, query } from './client';
import type { Customer, Page } from './types';

export interface CustomerInput {
  displayName: string;
  /** Omit to let the server derive a free slug from the name. */
  slug?: string;
  tags?: string[];
  associationIds?: string[];
}

export const customerKeys = {
  all: ['customers'] as const,
  list: (search: string) => ['customers', 'list', search] as const,
  search: (q: string) => ['customers', 'search', q] as const,
};

/** Paged customer list, optionally filtered by a search. */
export function useCustomerList(search: string) {
  return useInfiniteQuery({
    queryKey: customerKeys.list(search),
    queryFn: ({ pageParam, signal }) =>
      api<Page<Customer>>(`/customers${query({ search, after: pageParam })}`, { signal }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
    placeholderData: keepPreviousData,
  });
}

/** Quick search for pickers; idle until there is a query. */
export function useCustomerSearch(q: string) {
  return useQuery({
    queryKey: customerKeys.search(q),
    queryFn: ({ signal }) => api<Page<Customer>>(`/customers${query({ search: q, limit: 20 })}`, { signal }),
    enabled: q.trim() !== '',
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
}

/** Creates (no id) or updates a customer. */
export function useSaveCustomer() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id?: string; input: CustomerInput }) =>
      id
        ? api<Customer>(`/customers/${id}`, { method: 'PATCH', body: input })
        : api<Customer>('/customers', { method: 'POST', body: input }),
    // A rename also changes other customers' association snapshots.
    onSuccess: () => qc.invalidateQueries({ queryKey: customerKeys.all }),
  });
}
