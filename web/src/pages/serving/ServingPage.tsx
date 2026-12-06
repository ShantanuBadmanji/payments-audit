import { Alert, Badge, Button, Center, Group, Loader, Paper, Stack, Text } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconInfoCircle } from '@tabler/icons-react';
import { useState } from 'react';
import { isApiError } from '../../api/client';
import { useDeliver, usePendingQueue, useWithdrawShort } from '../../api/transactions';
import { delivered, remaining, type LineItem, type Transaction } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { DeliverModal, ShortModal } from '../../components/Delivery';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { formatAge, formatDateTime } from '../../lib/dates';
import { useNow } from '../../lib/useNow';

/**
 * What the person serving sees: orders with items still to hand over,
 * oldest first. They record what was delivered, in as many steps as it
 * takes, and ask for the rest to be closed when it can't be delivered. They
 * can't change the order or anything paid; a cashier settles requests.
 */
export default function ServingPage() {
  const { profile } = useAuth();
  const tz = profile?.org?.timezone ?? 'UTC';
  const now = useNow();
  const queue = usePendingQueue(null);
  const orders = queue.data?.items ?? [];
  const [delivering, setDelivering] = useState<{ txn: Transaction; line: LineItem } | null>(null);
  const [shorting, setShorting] = useState<{ txn: Transaction; line: LineItem } | null>(null);

  return (
    <Stack>
      <PageHeader title="Serving" />
      <Text c="dimmed" size="sm" maw={720}>
        Hand over what was ordered and record it here. If part of an item can't be delivered, send a request: the cashier
        decides what happens to the money.
      </Text>

      {queue.isError && !queue.data ? (
        <LoadError what="pending orders" onRetry={() => void queue.refetch()} />
      ) : queue.isPending ? (
        <Center py="xl">
          <Loader aria-label="Loading orders" />
        </Center>
      ) : orders.length === 0 ? (
        <Text c="dimmed" py="lg">
          Nothing waiting to be served.
        </Text>
      ) : (
        <Stack gap="sm">
          {orders.map((t) => (
            <Paper key={t.id} withBorder radius="md" p="sm" component="article" aria-label={`Order for ${t.customer.displayName}`}>
              <Group justify="space-between" wrap="nowrap" mb="xs">
                <Text fw={600}>{t.customer.displayName}</Text>
                <Text size="xs" c="dimmed" title={formatDateTime(t.createdAt, tz)}>
                  {formatAge(t.createdAt, now)}
                </Text>
              </Group>
              <Stack gap="xs">
                {t.lineItems
                  .filter((l) => l.fulfillmentStatus === 'PENDING')
                  .map((l) => (
                    <ServeLine
                      key={l.lineId}
                      txn={t}
                      line={l}
                      onDeliverSome={() => setDelivering({ txn: t, line: l })}
                      onShort={() => setShorting({ txn: t, line: l })}
                    />
                  ))}
              </Stack>
            </Paper>
          ))}
        </Stack>
      )}
      {queue.data?.nextCursor && (
        <Text size="xs" c="dimmed">
          Showing the {orders.length} oldest orders. More appear as these are done.
        </Text>
      )}
      {delivering && <DeliverModal txn={delivering.txn} line={delivering.line} onClose={() => setDelivering(null)} />}
      {shorting && <ShortModal txn={shorting.txn} line={shorting.line} onClose={() => setShorting(null)} />}
    </Stack>
  );
}

function ServeLine({
  txn,
  line,
  onDeliverSome,
  onShort,
}: {
  txn: Transaction;
  line: LineItem;
  onDeliverSome: () => void;
  onShort: () => void;
}) {
  const deliver = useDeliver();
  const withdraw = useWithdrawShort();
  const left = remaining(line);
  const done = delivered(line);
  const who = txn.customer.displayName;
  const fail = (err: unknown) =>
    notifications.show({
      color: 'red',
      title: "Couldn't update the order",
      message: isApiError(err) ? (Object.values(err.fields)[0] ?? err.message) : 'Check your connection and try again.',
    });

  return (
    <Stack gap={4}>
      <Group justify="space-between" wrap="wrap" gap="xs">
        <Stack gap={0}>
          <Text fw={500}>
            {line.name}{' '}
            <Text span fw={700}>
              ×{line.quantity}
            </Text>
          </Text>
          <Text size="sm" c="dimmed">
            {done > 0 ? `${done} of ${line.quantity} delivered, ${left} to go` : `${left} to deliver`}
          </Text>
        </Stack>
        {line.shortfall ? (
          <Group gap="xs">
            <Badge variant="light" color="yellow" c="var(--color-text)" tt="none">
              Waiting for a cashier
            </Badge>
            <Button
              size="compact-md"
              variant="default"
              loading={withdraw.isPending}
              aria-label={`Withdraw request for ${line.name} for ${who}`}
              onClick={() => withdraw.mutate({ id: txn.id, lineId: line.lineId }, { onError: fail })}
            >
              Withdraw
            </Button>
          </Group>
        ) : (
          <Group gap={6}>
            <Button
              size="md"
              loading={deliver.isPending}
              aria-label={`Deliver all of ${line.name} for ${who}`}
              onClick={() => deliver.mutate({ id: txn.id, lineId: line.lineId, quantity: left }, { onError: fail })}
            >
              {left === line.quantity ? 'Delivered' : `Deliver ${left}`}
            </Button>
            {left > 1 && (
              <Button size="md" variant="default" aria-label={`Deliver some of ${line.name} for ${who}`} onClick={onDeliverSome}>
                Some…
              </Button>
            )}
            <Button size="md" variant="default" aria-label={`Can't deliver the rest of ${line.name} for ${who}`} onClick={onShort}>
              Can't deliver
            </Button>
          </Group>
        )}
      </Group>
      {line.shortfall && (
        <Text size="sm">
          You asked to close {line.shortfall.qty} as short: {line.shortfall.reason}
        </Text>
      )}
      {!line.shortfall && line.shortfallNote && (
        <Alert color="yellow" icon={<IconInfoCircle size={18} />} p="xs" title="The cashier said no">
          {line.shortfallNote}
        </Alert>
      )}
    </Stack>
  );
}
