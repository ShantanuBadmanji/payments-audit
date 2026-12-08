import { Anchor, Badge, Button, Card, Center, Group, Loader, Paper, SegmentedControl, Stack, Text, Title } from '@mantine/core';
import { useLocalStorage } from '@mantine/hooks';
import { IconChecks, IconClockExclamation } from '@tabler/icons-react';
import { useId, useState } from 'react';
import { usePendingQueue, useTransactionCount } from '../../api/transactions';
import { delivered, type FulfillmentStatus, type LineItem, type Transaction } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { ShortModal } from '../../components/Delivery';
import { PendingLineActions, useFulfill } from '../../components/Fulfillment';
import { LoadError } from '../../components/LoadError';
import { addDays, formatAge, formatDateTime, todayIn } from '../../lib/dates';
import { formatCount } from '../../lib/money';
import { useNow } from '../../lib/useNow';
import classes from './CounterPage.module.css';

export type PendingScope = 'today' | '7d' | 'all';

const SCOPES: { value: PendingScope; label: string }[] = [
  { value: 'today', label: 'Today' },
  { value: '7d', label: '7 days' },
  { value: 'all', label: 'All' },
];

const EMPTY: Record<PendingScope, string> = {
  today: 'Nothing waiting from today.',
  '7d': 'Nothing waiting from the last 7 days.',
  all: 'Nothing waiting.',
};

/** The first day a scope shows, in the org's timezone; null for every day. */
function scopeStart(scope: PendingScope, today: string): string | null {
  if (scope === 'all') return null;
  return scope === '7d' ? addDays(today, -6) : today;
}

/**
 * The counter's work queue: orders with items still to hand over, oldest
 * first, refreshed every few seconds. It shows today's orders unless the
 * cashier picks a wider scope (remembered on this device); orders left from
 * earlier days are counted so they can't be forgotten. Reports always cover
 * every date.
 */
export function PendingPanel({ onOpen }: { onOpen: (t: Transaction) => void }) {
  const { profile } = useAuth();
  const tz = profile?.org?.timezone ?? 'UTC';
  const now = useNow();
  const [stored, setScope] = useLocalStorage<string>({
    key: 'pams.pendingScope',
    defaultValue: 'today',
    getInitialValueInEffect: false,
  });
  const scope: PendingScope = stored === '7d' || stored === 'all' ? stored : 'today';
  const start = scopeStart(scope, todayIn(tz, new Date(now)));
  const queue = usePendingQueue(start);
  const older = useTransactionCount({ status: 'PENDING', end: start ? addDays(start, -1) : undefined }, start !== null);
  const olderCount = start ? (older.data ?? 0) : 0;
  const fulfill = useFulfill();
  const [shorting, setShorting] = useState<{ txn: Transaction; line: LineItem } | null>(null);
  const titleId = useId();
  const orders = queue.data?.items ?? [];
  const more = Boolean(queue.data?.nextCursor);

  const setLines = (t: Transaction, lines: LineItem[], status: FulfillmentStatus) =>
    fulfill.set(
      t,
      lines.map((l) => ({ lineId: l.lineId, status, from: 'PENDING' })),
    );

  return (
    <Card className={classes.pending} padding="md" component="section" aria-labelledby={titleId}>
      <Group justify="space-between" mb="sm">
        <Title order={2} size="h4" id={titleId}>
          Pending orders
        </Title>
        {orders.length > 0 && (
          <Badge variant="light" color="pamsSlate" c="var(--color-text)" aria-label={`${orders.length}${more ? ' or more' : ''} orders`}>
            {orders.length}
            {more && '+'}
          </Badge>
        )}
      </Group>
      <SegmentedControl
        size="xs"
        fullWidth
        mb="sm"
        value={scope}
        onChange={setScope}
        data={SCOPES}
        aria-label="Show pending orders from"
      />

      {queue.isError && !queue.data ? (
        <LoadError what="pending orders" onRetry={() => void queue.refetch()} />
      ) : queue.isPending ? (
        <Center py="md">
          <Loader size="sm" aria-label="Loading pending orders" />
        </Center>
      ) : orders.length === 0 ? (
        <Text c="dimmed" size="sm">
          {EMPTY[scope]} New sales show up here until every item is handed over.
        </Text>
      ) : (
        // While another scope loads, the previous list stays, dimmed.
        <div
          className={classes.pendingList}
          style={{ opacity: queue.isPlaceholderData ? 0.55 : 1, transition: 'opacity 120ms' }}
          aria-busy={queue.isFetching}
        >
          <Stack gap="sm">
            {orders.map((t) => {
              const pending = t.lineItems.filter((l) => l.fulfillmentStatus === 'PENDING');
              const done = t.lineItems.length - pending.length;
              return (
                <Paper key={t.id} withBorder radius="md" p="xs" component="article" aria-label={`Order for ${t.customer.displayName}`}>
                  <Group justify="space-between" wrap="nowrap" gap="xs" mb={4}>
                    <Anchor component="button" type="button" fw={600} size="sm" truncate onClick={() => onOpen(t)}>
                      {t.customer.displayName}
                    </Anchor>
                    <Text size="xs" c="dimmed" title={formatDateTime(t.createdAt, tz)} style={{ whiteSpace: 'nowrap' }}>
                      {formatAge(t.createdAt, now)}
                    </Text>
                  </Group>
                  <Stack gap={4}>
                    {pending.map((l) => (
                      <Group key={l.lineId} wrap="nowrap" gap="xs">
                        <Text size="sm" style={{ flex: 1, minWidth: 0 }} truncate>
                          {l.name}
                          {l.quantity > 1 && (
                            <Text span fw={700}>
                              {' '}
                              ×{l.quantity}
                            </Text>
                          )}
                          {delivered(l) > 0 && (
                            <Text span size="xs" c="dimmed">
                              {' '}
                              ({delivered(l)} delivered)
                            </Text>
                          )}
                        </Text>
                        {l.shortfall ? (
                          <Badge variant="light" color="yellow" c="var(--color-text)" tt="none">
                            Close requested
                          </Badge>
                        ) : (
                          <PendingLineActions
                            line={l}
                            context={`for ${t.customer.displayName}`}
                            busy={fulfill.busy.has(l.lineId)}
                            // Failing a line credits the customer, so it asks why first.
                            onSet={(s) => (s === 'FAILED' ? setShorting({ txn: t, line: l }) : setLines(t, [l], s))}
                          />
                        )}
                      </Group>
                    ))}
                  </Stack>
                  {(pending.length > 1 || done > 0) && (
                    <Group justify="space-between" mt={6} gap="xs">
                      <Text size="xs" c="dimmed">
                        {done > 0 ? `${done} of ${t.lineItems.length} items done` : ''}
                      </Text>
                      {pending.filter((l) => !l.shortfall).length > 1 && (
                        <Button
                          size="compact-sm"
                          variant="subtle"
                          leftSection={<IconChecks size={16} />}
                          disabled={pending.some((l) => fulfill.busy.has(l.lineId))}
                          onClick={() =>
                            setLines(
                              t,
                              pending.filter((l) => !l.shortfall),
                              'FULFILLED',
                            )
                          }
                          aria-label={`Mark all fulfilled for ${t.customer.displayName}`}
                        >
                          All fulfilled
                        </Button>
                      )}
                    </Group>
                  )}
                </Paper>
              );
            })}
          </Stack>
        </div>
      )}
      {more && (
        <Text size="xs" c="dimmed" mt="xs">
          Showing the {orders.length} oldest. More appear as these are done.
        </Text>
      )}
      {shorting && <ShortModal txn={shorting.txn} line={shorting.line} onClose={() => setShorting(null)} />}
      {olderCount > 0 && (
        <Group gap={6} mt="xs" wrap="nowrap">
          <IconClockExclamation size={16} aria-hidden style={{ flexShrink: 0, color: 'var(--color-text-muted)' }} />
          <Text size="xs">
            {formatCount(olderCount)} {olderCount === 1 ? 'order' : 'orders'} from earlier days still pending.{' '}
            <Anchor component="button" type="button" size="xs" onClick={() => setScope('all')}>
              Show all
            </Anchor>
          </Text>
        </Group>
      )}
    </Card>
  );
}
