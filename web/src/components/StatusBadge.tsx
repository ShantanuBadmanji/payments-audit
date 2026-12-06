import { Badge, Group } from '@mantine/core';
import type { ReactNode } from 'react';
import type { FulfillmentStatus, Transaction } from '../api/types';

// Dark text on light tints keeps every badge above 4.5:1 (Mantine's default
// light badges for yellow/green fall below that).
const TONES = {
  positive: { bg: '#d3f9d8', c: '#1b4d26' },
  negative: { bg: '#ffe3e3', c: '#8a1c1c' },
  warning: { bg: '#fff3bf', c: '#5c3d00' },
  neutral: { bg: '#e9ecef', c: '#343a40' },
  info: { bg: '#d5f0ec', c: '#1f5f57' },
} as const;

export type Tone = keyof typeof TONES;

/** A small label in one of the accessible tones. */
export function ToneBadge({ tone, children }: { tone: Tone; children: ReactNode }) {
  return (
    <Badge bg={TONES[tone].bg} c={TONES[tone].c} tt="none" radius="sm" fw={600}>
      {children}
    </Badge>
  );
}

const STYLES: Record<FulfillmentStatus | 'DEPRECATED', { tone: Tone; label: string }> = {
  PENDING: { tone: 'warning', label: 'Pending' },
  FULFILLED: { tone: 'positive', label: 'Fulfilled' },
  FAILED: { tone: 'negative', label: 'Failed' },
  DEPRECATED: { tone: 'neutral', label: 'Deprecated' },
};

export function StatusBadge({ status, count }: { status: FulfillmentStatus | 'DEPRECATED'; count?: number }) {
  const s = STYLES[status];
  return <ToneBadge tone={s.tone}>{count !== undefined ? `${count} ${s.label.toLowerCase()}` : s.label}</ToneBadge>;
}

/** Summarizes line statuses: "Fulfilled", or "2 pending" + "1 failed". */
export function TransactionStatus({ txn }: { txn: Pick<Transaction, 'deprecated' | 'lineItems'> }) {
  if (txn.deprecated) return <StatusBadge status="DEPRECATED" />;
  const count = (s: FulfillmentStatus) => txn.lineItems.filter((l) => l.fulfillmentStatus === s).length;
  const pending = count('PENDING');
  const failed = count('FAILED');
  if (pending === 0 && failed === 0) return <StatusBadge status="FULFILLED" />;
  return (
    <Group gap={4} wrap="nowrap">
      {pending > 0 && <StatusBadge status="PENDING" count={pending} />}
      {failed > 0 && <StatusBadge status="FAILED" count={failed} />}
    </Group>
  );
}
