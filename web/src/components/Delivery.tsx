import { Button, Group, Modal, Stack, Text } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useState } from 'react';
import { isApiError } from '../api/client';
import { useDeliver, useRequestShort } from '../api/transactions';
import { delivered, remaining, type LineItem, type Transaction } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { formatMoney } from '../lib/money';
import { QuantitySelect } from './QuantitySelect';
import { ReasonPicker, SHORT_REASONS, useRecentReasons } from './ReasonPicker';

function failure(err: unknown, fallback: string): string {
  if (!isApiError(err)) return fallback;
  return Object.values(err.fields)[0] ?? err.message;
}

/** "2 of 5 delivered", or nothing when there is nothing to say yet. */
export function deliveryNote(l: LineItem): string {
  const d = delivered(l);
  if (l.shortQty > 0) return `${d} of ${l.quantity} delivered, ${l.shortQty} closed as short`;
  return d > 0 && d < l.quantity ? `${d} of ${l.quantity} delivered` : '';
}

/** Records that some, but maybe not all, of a line was handed over. */
export function DeliverModal({ txn, line, onClose }: { txn: Transaction; line: LineItem; onClose: () => void }) {
  const deliver = useDeliver();
  const left = remaining(line);
  const [n, setN] = useState(1);
  const valid = n >= 1 && n <= left;
  return (
    <Modal opened onClose={onClose} title={`Deliver ${line.name}`}>
      <Stack>
        <Text size="sm">
          {left} of {line.quantity} still to hand over to {txn.customer.displayName}.
        </Text>
        <QuantitySelect label="How many were delivered?" showLabel value={n} onChange={setN} max={left} autoFocus />
        {deliver.isError && (
          <Text size="sm" c="var(--color-error-text)" role="alert">
            {failure(deliver.error, "Couldn't save. Please try again.")}
          </Text>
        )}
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>
            Cancel
          </Button>
          <Button
            disabled={!valid}
            loading={deliver.isPending}
            onClick={() =>
              deliver.mutate(
                { id: txn.id, lineId: line.lineId, quantity: n },
                {
                  onSuccess: () => {
                    notifications.show({ color: 'teal', message: `Delivered ${n} × ${line.name} to ${txn.customer.displayName}` });
                    onClose();
                  },
                },
              )
            }
          >
            Record delivery
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}

/**
 * Closes the undelivered rest of a line as short. A cashier does it at once
 * and the value becomes the customer's credit; anyone else sends a request
 * for a cashier to decide.
 */
export function ShortModal({ txn, line, onClose }: { txn: Transaction; line: LineItem; onClose: () => void }) {
  const { can } = useAuth();
  const settles = can('transactions:settle');
  const request = useRequestShort();
  const [reason, setReason] = useState('');
  const [, remember] = useRecentReasons('short');
  const left = remaining(line);
  const value = formatMoney(left * line.price, txn.currency);
  const valid = reason.trim().length >= 3;
  return (
    <Modal opened onClose={onClose} title={settles ? 'Close the rest as short' : "Can't deliver the rest"}>
      <Stack>
        <Text size="sm">
          {left} × {line.name} for {txn.customer.displayName} {left === 1 ? "isn't" : "aren't"} delivered.{' '}
          {settles
            ? `${value} will be credited to ${txn.customer.displayName} and can pay for a later order. The sale total doesn't change.`
            : `A cashier will decide what happens next. Nothing changes until they do.`}
        </Text>
        <ReasonPicker
          label="Why?"
          presets={SHORT_REASONS}
          storageKey="short"
          onChange={setReason}
          error={request.isError ? failure(request.error, "Couldn't save. Please try again.") : undefined}
        />
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>
            Cancel
          </Button>
          <Button
            color={settles ? 'red.9' : undefined}
            disabled={!valid}
            loading={request.isPending}
            onClick={() =>
              request.mutate(
                { id: txn.id, lineId: line.lineId, reason: reason.trim() },
                {
                  onSuccess: () => {
                    // Reasons in the shop's own words become quick picks on this device.
                    if (!SHORT_REASONS.includes(reason.trim())) remember(reason);
                    notifications.show({
                      color: 'teal',
                      message: settles
                        ? `${value} credited to ${txn.customer.displayName}`
                        : `Asked a cashier to close ${line.name} for ${txn.customer.displayName}`,
                    });
                    onClose();
                  },
                },
              )
            }
          >
            {settles ? 'Close as short' : 'Send request'}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
