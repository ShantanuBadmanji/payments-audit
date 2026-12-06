import { Anchor, Badge, Button, Card, Center, Group, Loader, Paper, Stack, Text, Title } from '@mantine/core';
import { IconChecks } from '@tabler/icons-react';
import { useId } from 'react';
import { usePendingQueue } from '../../api/transactions';
import type { FulfillmentStatus, LineItem, Transaction } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { PendingLineActions, useFulfill } from '../../components/Fulfillment';
import { LoadError } from '../../components/LoadError';
import { formatAge, formatDateTime } from '../../lib/dates';
import { useNow } from '../../lib/useNow';
import classes from './CounterPage.module.css';

/**
 * The counter's work queue: orders with items still to hand over, oldest
 * first, refreshed every few seconds.
 */
export function PendingPanel({ onOpen }: { onOpen: (t: Transaction) => void }) {
  const { profile } = useAuth();
  const tz = profile?.org?.timezone ?? 'UTC';
  const queue = usePendingQueue();
  const fulfill = useFulfill();
  const now = useNow();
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

      {queue.isError && !queue.data ? (
        <LoadError what="pending orders" onRetry={() => void queue.refetch()} />
      ) : queue.isPending ? (
        <Center py="md">
          <Loader size="sm" aria-label="Loading pending orders" />
        </Center>
      ) : orders.length === 0 ? (
        <Text c="dimmed" size="sm">
          Nothing waiting. New sales show up here until every item is handed over.
        </Text>
      ) : (
        <div className={classes.pendingList}>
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
                        </Text>
                        <PendingLineActions
                          line={l}
                          context={`for ${t.customer.displayName}`}
                          busy={fulfill.busy.has(l.lineId)}
                          onSet={(s) => setLines(t, [l], s)}
                        />
                      </Group>
                    ))}
                  </Stack>
                  {(pending.length > 1 || done > 0) && (
                    <Group justify="space-between" mt={6} gap="xs">
                      <Text size="xs" c="dimmed">
                        {done > 0 ? `${done} of ${t.lineItems.length} items done` : ''}
                      </Text>
                      {pending.length > 1 && (
                        <Button
                          size="compact-sm"
                          variant="subtle"
                          leftSection={<IconChecks size={16} />}
                          disabled={pending.some((l) => fulfill.busy.has(l.lineId))}
                          onClick={() => setLines(t, pending, 'FULFILLED')}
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
    </Card>
  );
}
