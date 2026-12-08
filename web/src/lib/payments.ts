import type { PaymentMethod } from '../api/types';

/** Payment methods offered at billing, in display order. */
export const PAYMENT_METHODS: PaymentMethod[] = ['CASH', 'UPI'];

/**
 * Where report money came from: a payment method, customer credit, or
 * (NONE) sales recorded before payment methods were.
 */
export type PaymentSource = PaymentMethod | 'CREDIT' | 'NONE';

export const PAYMENT_LABELS: Record<PaymentSource, string> = {
  CASH: 'Cash',
  UPI: 'UPI',
  CREDIT: 'Customer credit',
  NONE: 'Not recorded',
};

/**
 * Identity colors for payment sources: categorical slots 1–3 in fixed
 * order (validated: CVD ΔE ≥ 12.6, normal-vision ΔE ≥ 23 for every pair),
 * and a neutral gray for "not recorded", which is an unknown rather than a
 * category. Two of them are under 3:1 on white, so they always appear with
 * their label and amount.
 */
export const PAYMENT_COLORS: Record<PaymentSource, string> = {
  CASH: '#257de0',
  UPI: '#f47230',
  CREDIT: '#00b894',
  NONE: '#9e9e9e',
};

type Paid = { paymentMethod?: PaymentMethod; total: number; creditApplied: number };

/** How the part not covered by credit was paid. */
export function paidByLabel(t: Paid): string {
  if (t.paymentMethod) return PAYMENT_LABELS[t.paymentMethod];
  if (t.total - t.creditApplied > 0) return PAYMENT_LABELS.NONE;
  return t.creditApplied > 0 ? PAYMENT_LABELS.CREDIT : '–';
}

/** How a transaction was paid, in a few words: "UPI", "Cash + credit", "Customer credit". */
export function paidBySummary(t: Paid): string {
  const label = paidByLabel(t);
  return t.creditApplied > 0 && t.total - t.creditApplied > 0 ? `${label} + credit` : label;
}
