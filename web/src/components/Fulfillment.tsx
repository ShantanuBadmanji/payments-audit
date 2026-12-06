import { ActionIcon, Button, Group, Menu, Text, Tooltip } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconCheck, IconDotsVertical, IconX } from '@tabler/icons-react';
import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { isApiError } from '../api/client';
import { txnKeys, UNDO_WINDOW_MS, useSetFulfillment, type LineStatusChange } from '../api/transactions';
import type { FulfillmentStatus, LineItem, Transaction } from '../api/types';

const RESULT_TITLE: Record<FulfillmentStatus, string> = {
  PENDING: 'Back to pending',
  FULFILLED: 'Fulfilled',
  FAILED: 'Marked failed',
};

export interface Fulfill {
  /**
   * Sends the status changes. Routine steps (out of PENDING) confirm with an
   * Undo button; failures show the server's reason and refresh stale data.
   */
  set: (txn: Transaction, changes: LineStatusChange[]) => void;
  /** Line ids with a request in flight. */
  busy: ReadonlySet<string>;
}

export function useFulfill(): Fulfill {
  const qc = useQueryClient();
  const { mutateAsync } = useSetFulfillment();
  const [busy, setBusy] = useState<ReadonlySet<string>>(() => new Set());

  // mutateAsync rather than mutate: mutate's per-call callbacks only fire
  // for the latest call, and staff tap several lines in quick succession.
  const set = (txn: Transaction, changes: LineStatusChange[]) => {
    const ids = changes.map((c) => c.lineId);
    setBusy((b) => new Set([...b, ...ids]));
    mutateAsync({ id: txn.id, lines: changes })
      .then((saved) => {
        const names = changes.map((c) => {
          const l = saved.lineItems.find((x) => x.lineId === c.lineId);
          return l && l.quantity > 1 ? `${l.name} ×${l.quantity}` : (l?.name ?? 'Item');
        });
        const what = `${names.length === 1 ? names[0] : `${names.length} items`} · ${saved.customer.displayName}`;
        const status = changes[0].status;
        const routine = changes.every((c) => c.from === 'PENDING' && c.status !== 'PENDING');
        const id = `fulfillment-${saved.id}-${saved.version}`;
        notifications.show({
          id,
          color: status === 'FAILED' ? 'red' : 'teal',
          title: RESULT_TITLE[status],
          autoClose: routine ? 8000 : 4000,
          message: routine ? (
            <Group justify="space-between" wrap="nowrap" gap="xs">
              <Text size="sm">{what}</Text>
              <Button
                size="compact-sm"
                variant="subtle"
                onClick={() => {
                  notifications.hide(id);
                  set(
                    saved,
                    changes.map((c) => ({ lineId: c.lineId, status: 'PENDING', from: c.status })),
                  );
                }}
              >
                Undo
              </Button>
            </Group>
          ) : (
            what
          ),
        });
      })
      .catch((err: unknown) => {
        notifications.show({
          color: 'red',
          title: "Couldn't update the order",
          message: isApiError(err)
            ? (Object.values(err.fields)[0] ?? err.message)
            : 'Check your connection and try again.',
        });
        // Whatever went wrong, the screen may be out of date.
        void qc.invalidateQueries({ queryKey: txnKeys.all });
      })
      .finally(() =>
        setBusy((b) => {
          const next = new Set(b);
          ids.forEach((i) => next.delete(i));
          return next;
        }),
      );
  };

  return { set, busy };
}

/** Whether the user may change a line that is no longer pending (mirrors the server rule). */
export function canCorrectLine(line: LineItem, userId: string | undefined, canEdit: boolean, now: number): boolean {
  return canEdit || (line.updatedBy === userId && now - Date.parse(line.updatedAt) <= UNDO_WINDOW_MS);
}

/** Fulfilled / failed buttons for a pending line, sized for touch. */
export function PendingLineActions({
  line,
  context,
  busy,
  onSet,
}: {
  line: LineItem;
  /** Appended to the accessible labels, e.g. "for Alice", when lines from several orders share a screen. */
  context?: string;
  busy: boolean;
  onSet: (status: FulfillmentStatus) => void;
}) {
  const suffix = context ? ` ${context}` : '';
  return (
    <Group gap={6} wrap="nowrap">
      <Tooltip label="Fulfilled" openDelay={400}>
        <ActionIcon
          size={36}
          variant="default"
          aria-label={`Mark ${line.name} fulfilled${suffix}`}
          loading={busy}
          onClick={() => onSet('FULFILLED')}
        >
          <IconCheck size={20} color="var(--color-primary-strong)" />
        </ActionIcon>
      </Tooltip>
      <Tooltip label="Can't deliver (the customer is credited)" openDelay={400}>
        <ActionIcon
          size={36}
          variant="default"
          aria-label={`Can't deliver ${line.name}${suffix}`}
          disabled={busy}
          onClick={() => onSet('FAILED')}
        >
          <IconX size={20} color={busy ? undefined : 'var(--color-error-text)'} />
        </ActionIcon>
      </Tooltip>
    </Group>
  );
}

/** Menu to change a fulfilled or failed line (a correction). */
export function CorrectionMenu({
  line,
  busy,
  onSet,
  allowFailed = true,
}: {
  line: LineItem;
  busy: boolean;
  onSet: (status: FulfillmentStatus) => void;
  /** Failing a line credits the customer, which needs transactions:settle. */
  allowFailed?: boolean;
}) {
  const options = (['PENDING', 'FULFILLED', 'FAILED'] as const).filter(
    (s) => s !== line.fulfillmentStatus && (allowFailed || s !== 'FAILED'),
  );
  return (
    <Menu position="bottom-end" withinPortal>
      <Menu.Target>
        <ActionIcon size={36} variant="subtle" color="pamsSlate" aria-label={`Change status of ${line.name}`} loading={busy}>
          <IconDotsVertical size={18} />
        </ActionIcon>
      </Menu.Target>
      <Menu.Dropdown>
        {options.map((s) => (
          <Menu.Item key={s} onClick={() => onSet(s)}>
            {s === 'PENDING' ? 'Back to pending' : `Mark ${s.toLowerCase()}`}
          </Menu.Item>
        ))}
      </Menu.Dropdown>
    </Menu>
  );
}
