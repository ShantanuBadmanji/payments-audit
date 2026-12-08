import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, query } from './client';
import type { Item, ItemFacets, Page } from './types';

export interface ItemInput {
  name: string;
  /** Minor units of the org currency. */
  price: number;
  group: string;
  tags: string[];
}

export interface ItemFilter {
  search: string;
  group: string;
}

export const itemKeys = {
  all: ['items'] as const,
  list: (f: ItemFilter) => ['items', 'list', f] as const,
  facets: ['items', 'facets'] as const,
};

export function useItemList(filter: ItemFilter) {
  return useInfiniteQuery({
    queryKey: itemKeys.list(filter),
    queryFn: ({ pageParam, signal }) =>
      api<Page<Item>>(`/items${query({ search: filter.search, group: filter.group, after: pageParam })}`, { signal }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
    placeholderData: keepPreviousData,
  });
}

/** Groups and tags in use, for filters and autocomplete. */
export function useItemFacets() {
  return useQuery({
    queryKey: itemKeys.facets,
    queryFn: ({ signal }) => api<ItemFacets>('/items/facets', { signal }),
    staleTime: 60_000,
  });
}

export function useSaveItem() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id?: string; input: ItemInput }) =>
      id
        ? api<Item>(`/items/${id}`, { method: 'PATCH', body: input })
        : api<Item>('/items', { method: 'POST', body: input }),
    onSuccess: () => qc.invalidateQueries({ queryKey: itemKeys.all }),
  });
}

export function useDeleteItem() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api<void>(`/items/${id}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: itemKeys.all }),
  });
}
