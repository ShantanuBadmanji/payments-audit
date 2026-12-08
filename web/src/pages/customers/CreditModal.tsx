import { Button, Group, Loader, Modal, NumberInput, SegmentedControl, Stack, Table, Text, Textarea } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useState } from 'react';
import { useAdjustCredit, useCredit } from '../../api/credit';
import { isApiError } from '../../api/client';
import type { CreditKind, Customer } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { formatDateTime } from '../../lib/dates';
import { formatMoney, minorUnits, toMinor } from '../../lib/money';

const KIND_LABELS: Record<CreditKind, string> = {
  shortfall: 'Items not delivered',
  applied: 'Paid for an order',
  reversal: 'Order removed',
  adjust: 'Adjustment',
};

/**
 * A customer's credit: the balance, how it came about, and, for those who
 * may, a way to correct it by hand. Credit arises when ordered items can't
 * be delivered, and pays for later orders at the counter.
 */
export function CreditModal({ customer, onClose }: { customer: Customer; onClose: () => void }) {
  const { can, profile } = useAuth();
  const currency = profile?.org?.currency ?? 'USD';
  const tz = profile?.org?.timezone ?? 'UTC';
  const credit = useCredit(customer.id);
  const adjust = useAdjustCredit(customer.id);
  const [direction, setDirection] = useState<'add' | 'take'>('add');
  const [amount, setAmount] = useState<string | number>('');
  const [reason, setReason] = useState('');

  const minor = toMinor(String(amount), currency);
  const valid = minor !== null && minor > 0 && reason.trim().length >= 3;
  const entries = credit.data?.entries.items ?? [];
  const err = adjust.isError && isApiError(adjust.error) ? adjust.error : null;

  return (
    <Modal opened onClose={onClose} title={`Credit for ${customer.displayName}`} size="lg">
      <Stack>
        {credit.isPending ? (
          <Loader size="sm" aria-label="Loading credit" />
        ) : credit.isError ? (
          <Text c="var(--color-error-text)" role="alert">
            Couldn't load the credit.
          </Text>
        ) : (
          <>
            <Group justify="space-between">
              <Text>Balance</Text>
              <Text fw={700} size="xl" style={{ fontVariantNumeric: 'tabular-nums' }}>
                {formatMoney(credit.data.balance, currency)}
              </Text>
            </Group>
            <Text size="sm" c="dimmed">
              Credit comes from items that were paid for but couldn't be delivered. It is used first on the customer's next order.
            </Text>
            {entries.length === 0 ? (
              <Text size="sm" c="dimmed">
                No credit activity yet.
              </Text>
            ) : (
              <Table verticalSpacing={4} fz="sm">
                <Table.Thead>
                  <Table.Tr>
                    <Table.Th>When</Table.Th>
                    <Table.Th>What</Table.Th>
                    <Table.Th ta="right">Amount</Table.Th>
                    <Table.Th ta="right">Balance</Table.Th>
                  </Table.Tr>
                </Table.Thead>
                <Table.Tbody>
                  {entries.map((e) => (
                    <Table.Tr key={e.id}>
                      <Table.Td style={{ whiteSpace: 'nowrap' }}>{formatDateTime(e.createdAt, tz)}</Table.Td>
                      <Table.Td>
                        {KIND_LABELS[e.kind]}
                        {e.reason && (
                          <Text size="xs" c="dimmed">
                            {e.reason} · {e.createdByName}
                          </Text>
                        )}
                      </Table.Td>
                      <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                        {e.amount < 0 ? '−' : '+'}
                        {formatMoney(Math.abs(e.amount), currency)}
                      </Table.Td>
                      <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                        {formatMoney(e.balance, currency)}
                      </Table.Td>
                    </Table.Tr>
                  ))}
                </Table.Tbody>
              </Table>
            )}
            {credit.data.entries.nextCursor && (
              <Text size="xs" c="dimmed">
                Showing the latest {entries.length} entries.
              </Text>
            )}
          </>
        )}

        {can('customers:credit') && (
          <Stack gap="xs" component="form" onSubmit={(e) => e.preventDefault()} aria-label="Adjust credit">
            <Text fw={600}>Adjust by hand</Text>
            <SegmentedControl
              aria-label="Direction"
              value={direction}
              onChange={(v) => setDirection(v as 'add' | 'take')}
              data={[
                { value: 'add', label: 'Add credit' },
                { value: 'take', label: 'Take back' },
              ]}
            />
            <NumberInput
              label="Amount"
              value={amount}
              onChange={setAmount}
              min={0}
              decimalScale={minorUnits(currency)}
              allowNegative={false}
              error={err?.fields.amount}
            />
            <Textarea
              label="Reason"
              description="Recorded in the activity log."
              value={reason}
              onChange={(e) => setReason(e.currentTarget.value)}
              maxLength={200}
              autosize
              minRows={2}
              error={err?.fields.reason}
            />
            {err && Object.keys(err.fields).length === 0 && (
              <Text c="var(--color-error-text)" size="sm" role="alert">
                {err.message}
              </Text>
            )}
            <Group justify="flex-end">
              <Button variant="default" onClick={onClose}>
                Close
              </Button>
              <Button
                disabled={!valid}
                loading={adjust.isPending}
                onClick={() =>
                  minor !== null &&
                  adjust.mutate(
                    { amount: direction === 'add' ? minor : -minor, reason: reason.trim() },
                    {
                      onSuccess: () => {
                        notifications.show({ color: 'teal', message: 'Credit updated' });
                        setAmount('');
                        setReason('');
                      },
                    },
                  )
                }
              >
                Save adjustment
              </Button>
            </Group>
          </Stack>
        )}
      </Stack>
    </Modal>
  );
}
