import { Badge, Group } from '@mantine/core';
import type { FulfillmentStatus, Transaction } from '../api/types';

// Dark text on light tints keeps every badge above 4.5:1 (Mantine's default
// light badges for yellow/green fall below that).
const STYLES: Record<FulfillmentStatus | 'DEPRECATED', { bg: string; c: string; label: string }> = {
  PENDING: { bg: '#fff3bf', c: '#5c3d00', label: 'Pending' },
  FULFILLED: { bg: '#d3f9d8', c: '#1b4d26', label: 'Fulfilled' },
  FAILED: { bg: '#ffe3e3', c: '#8a1c1c', label: 'Failed' },
  DEPRECATED: { bg: '#e9ecef', c: '#343a40', label: 'Deprecated' },
};

export function StatusBadge({ status, count }: { status: FulfillmentStatus | 'DEPRECATED'; count?: number }) {
  const s = STYLES[status];
  return (
    <Badge bg={s.bg} c={s.c} tt="none" radius="sm" fw={600}>
      {count !== undefined ? `${count} ${s.label.toLowerCase()}` : s.label}
    </Badge>
  );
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
