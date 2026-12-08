import { Badge, Button, Card, Group, Modal, Paper, Stack, Text, Textarea, Title } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useId, useState } from 'react';
import { isApiError } from '../../api/client';
import { useSettleShort, useShortfallQueue } from '../../api/transactions';
import type { LineItem, Shortfall, Transaction } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { formatAge } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useNow } from '../../lib/useNow';
import classes from './CounterPage.module.css';

interface Request {
  txn: Transaction;
  line: LineItem & { shortfall: Shortfall };
}

/**
 * Requests from the person serving to close an item as short. Approving
 * turns the undelivered value into the customer's credit; rejecting sends
 * the line back to them with a reason. Nothing is shown when nothing waits.
 */
export function ShortfallQueue() {
  const { can } = useAuth();
  const queue = useShortfallQueue(can('transactions:settle'));
  const settle = useSettleShort();
  const now = useNow();
  const titleId = useId();
  const [rejecting, setRejecting] = useState<Request | null>(null);

  const requests: Request[] = (queue.data?.items ?? []).flatMap((txn) =>
    txn.lineItems.flatMap((line) => (line.shortfall ? [{ txn, line: line as Request['line'] }] : [])),
  );
  if (requests.length === 0) return null;

  const fail = (err: unknown) =>
    notifications.show({
      color: 'red',
      title: "Couldn't settle",
      message: isApiError(err) ? (Object.values(err.fields)[0] ?? err.message) : 'Check your connection and try again.',
    });

  return (
    <Card className={classes.pending} padding="md" component="section" aria-labelledby={titleId}>
      <Group justify="space-between" mb="sm">
        <Title order={2} size="h4" id={titleId}>
          Shortfalls to settle
        </Title>
        <Badge variant="light" color="yellow" c="var(--color-text)" aria-label={`${requests.length} requests`}>
          {requests.length}
        </Badge>
      </Group>
      <Stack gap="sm">
        {requests.map(({ txn, line }) => {
          const value = formatMoney(line.shortfall.qty * line.price, txn.currency);
          const who = txn.customer.displayName;
          return (
            <Paper key={line.lineId} withBorder radius="md" p="xs" component="article" aria-label={`Shortfall for ${who}`}>
              <Text size="sm" fw={600}>
                {who}
              </Text>
              <Text size="sm">
                {line.name} ×{line.shortfall.qty} of {line.quantity} not delivered ({value})
              </Text>
              <Text size="xs" c="dimmed">
                “{line.shortfall.reason}” · {line.shortfall.requestedByName}, {formatAge(line.shortfall.requestedAt, now)}
              </Text>
              <Group gap="xs" mt={6}>
                <Button
                  size="compact-md"
                  loading={settle.isPending && settle.variables?.lineId === line.lineId}
                  aria-label={`Approve closing ${line.name} for ${who}`}
                  onClick={() =>
                    settle.mutate(
                      { id: txn.id, lineId: line.lineId, decision: 'approve' },
                      {
                        onSuccess: () => notifications.show({ color: 'teal', message: `${value} credited to ${who}` }),
                        onError: fail,
                      },
                    )
                  }
                >
                  Approve, credit {value}
                </Button>
                <Button
                  size="compact-md"
                  variant="default"
                  aria-label={`Reject closing ${line.name} for ${who}`}
                  onClick={() => setRejecting({ txn, line })}
                >
                  Reject
                </Button>
              </Group>
            </Paper>
          );
        })}
      </Stack>
      {rejecting && <RejectModal request={rejecting} onClose={() => setRejecting(null)} />}
    </Card>
  );
}

function RejectModal({ request: { txn, line }, onClose }: { request: Request; onClose: () => void }) {
  const settle = useSettleShort();
  const [note, setNote] = useState('');
  return (
    <Modal opened onClose={onClose} title="Reject the request">
      <Stack>
        <Text size="sm">
          {line.name} ×{line.shortfall.qty} for {txn.customer.displayName} goes back to {line.shortfall.requestedByName}. Tell them
          why, so they know what to do next.
        </Text>
        <Textarea
          label="Reason"
          value={note}
          onChange={(e) => setNote(e.currentTarget.value)}
          maxLength={200}
          autosize
          minRows={2}
          data-autofocus
          error={settle.isError ? (isApiError(settle.error) ? settle.error.message : "Couldn't save. Please try again.") : undefined}
        />
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>
            Cancel
          </Button>
          <Button
            disabled={note.trim().length === 0}
            loading={settle.isPending}
            onClick={() =>
              settle.mutate(
                { id: txn.id, lineId: line.lineId, decision: 'reject', note: note.trim() },
                { onSuccess: onClose },
              )
            }
          >
            Reject
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
