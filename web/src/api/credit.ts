import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from './client';
import type { CreditEntry, Page } from './types';

export interface CreditView {
  balance: number;
  entries: Page<CreditEntry>;
}

export const creditKeys = {
  all: ['credit'] as const,
  customer: (id: string) => ['credit', id] as const,
};

/** A customer's credit balance and latest ledger entries. */
export function useCredit(customerId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: creditKeys.customer(customerId ?? ''),
    queryFn: ({ signal }) => api<CreditView>(`/customers/${customerId}/credit?limit=20`, { signal }),
    enabled: enabled && customerId !== undefined,
  });
}

/** Changes a balance by hand (positive adds credit); a reason is required. */
export function useAdjustCredit(customerId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { amount: number; reason: string }) =>
      api<CreditView>(`/customers/${customerId}/credit`, { method: 'POST', body: v }),
    onSuccess: (view) => {
      qc.setQueryData(creditKeys.customer(customerId), view);
      void qc.invalidateQueries({ queryKey: ['customers'] });
      void qc.invalidateQueries({ queryKey: ['audit'] });
    },
  });
}
