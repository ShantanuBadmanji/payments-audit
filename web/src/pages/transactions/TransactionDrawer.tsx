import {
  ActionIcon,
  Alert,
  Button,
  Center,
  Divider,
  Drawer,
  Group,
  Loader,
  Modal,
  Select,
  Stack,
  Table,
  Text,
  Textarea,
  Timeline,
  Title,
  Tooltip,
  VisuallyHidden,
} from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle, IconBan, IconChecks, IconLock, IconPencil, IconX } from '@tabler/icons-react';
import { useMemo, useState } from 'react';
import { isApiError } from '../../api/client';
import { useItemList } from '../../api/items';
import {
  useAuditTrail,
  useDeprecateTransaction,
  useTransaction,
  useUpdateTransaction,
  type LineEdit,
  type TransactionEdit,
} from '../../api/transactions';
import type { AuditAction, CustomerRef, FulfillmentStatus, LineItem, PaymentMethod, Transaction } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { CustomerSelect } from '../../components/CustomerSelect';
import { deliveryNote, ShortModal } from '../../components/Delivery';
import { canCorrectLine, CorrectionMenu, PendingLineActions, useFulfill, type Fulfill } from '../../components/Fulfillment';
import { PaymentMethodPicker } from '../../components/PaymentMethodPicker';
import { QuantitySelect } from '../../components/QuantitySelect';
import { StatusBadge } from '../../components/StatusBadge';
import { ACTION_LABELS } from '../../lib/audit';
import { formatDateTime, formatWhen } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { PAYMENT_LABELS } from '../../lib/payments';
import { useNow } from '../../lib/useNow';

interface DrawerProps {
  id: string | null;
  /** The list row, shown immediately while the latest copy loads. */
  initial?: Transaction;
  onClose: () => void;
}

export function TransactionDrawer({ id, initial, onClose }: DrawerProps) {
  const { can, profile } = useAuth();
  const tz = profile?.org?.timezone ?? 'UTC';
  const txn = useTransaction(id, initial);
  const [editing, setEditing] = useState(false);
  const [deprecating, setDeprecating] = useState(false);
  const [shorting, setShorting] = useState<LineItem | null>(null);
  const fulfill = useFulfill();
  const now = useNow();
  const t = txn.data;
  const canFulfill = can('transactions:fulfill') && t !== undefined && !t.deprecated;
  const pending = t?.lineItems.filter((l) => l.fulfillmentStatus === 'PENDING') ?? [];
  const showAll = canFulfill && pending.length > 1;

  const close = () => {
    setEditing(false);
    onClose();
  };

  return (
    <Drawer
      opened={id !== null}
      onClose={close}
      position="right"
      size="lg"
      title={t ? `Sale to ${t.customer.displayName}` : 'Transaction'}
    >
      {!t ? (
        txn.isError ? (
          <Alert color="red" role="alert">
            Couldn't load this transaction.
          </Alert>
        ) : (
          <Center py="xl">
            <Loader aria-label="Loading transaction" />
          </Center>
        )
      ) : (
        <Stack>
          <Text size="sm" c="dimmed">
            {formatDateTime(t.createdAt, tz)} · recorded by {t.createdByName || 'unknown'}
          </Text>
          {t.deprecated && (
            <Alert color="gray" icon={<IconBan size={18} />} title="Deprecated">
              {t.deprecatedReason}
              {t.deprecatedAt && (
                <Text size="xs" c="dimmed" mt={4}>
                  {formatDateTime(t.deprecatedAt, tz)} · excluded from lists and reports
                </Text>
              )}
            </Alert>
          )}

          {editing ? (
            <EditTransaction txn={t} onDone={() => setEditing(false)} onReload={() => void txn.refetch()} />
          ) : (
            <>
              <LinesTable
                txn={t}
                tz={tz}
                actions={
                  canFulfill
                    ? {
                        fulfill,
                        canEdit: can('transactions:edit'),
                        canSettle: can('transactions:settle'),
                        userId: profile?.user.id,
                        now,
                        onShort: setShorting,
                      }
                    : undefined
                }
              />
              {!t.deprecated && (showAll || can('transactions:edit') || can('transactions:deprecate')) && (
                <Group>
                  {showAll && (
                    <Button
                      leftSection={<IconChecks size={16} />}
                      disabled={pending.some((l) => fulfill.busy.has(l.lineId))}
                      onClick={() =>
                        fulfill.set(
                          t,
                          pending.map((l) => ({ lineId: l.lineId, status: 'FULFILLED', from: 'PENDING' })),
                        )
                      }
                    >
                      Mark all fulfilled
                    </Button>
                  )}
                  {can('transactions:edit') && (
                    <Button leftSection={<IconPencil size={16} />} variant="default" onClick={() => setEditing(true)}>
                      Edit
                    </Button>
                  )}
                  {can('transactions:deprecate') && (
                    <Button leftSection={<IconBan size={16} />} variant="default" onClick={() => setDeprecating(true)}>
                      Deprecate
                    </Button>
                  )}
                </Group>
              )}
            </>
          )}

          {can('audit:read') && <History txnId={t.id} tz={tz} />}
        </Stack>
      )}
      {deprecating && t && <DeprecateModal txn={t} onClose={() => setDeprecating(false)} />}
      {shorting && t && <ShortModal txn={t} line={shorting} onClose={() => setShorting(null)} />}
    </Drawer>
  );
}

interface LineActions {
  fulfill: Fulfill;
  canEdit: boolean;
  canSettle: boolean;
  /** Opens the close-as-short dialog for a pending line. */
  onShort: (line: LineItem) => void;
  userId: string | undefined;
  now: number;
}

function LinesTable({ txn, tz, actions }: { txn: Transaction; tz: string; actions?: LineActions }) {
  return (
    <Table verticalSpacing="xs">
      <Table.Thead>
        <Table.Tr>
          <Table.Th>Item</Table.Th>
          <Table.Th ta="right">Qty</Table.Th>
          <Table.Th ta="right">Amount</Table.Th>
          <Table.Th>Status</Table.Th>
          {actions && (
            <Table.Th w={90}>
              <VisuallyHidden>Actions</VisuallyHidden>
            </Table.Th>
          )}
        </Table.Tr>
      </Table.Thead>
      <Table.Tbody>
        {txn.lineItems.map((l) => {
          const busy = actions?.fulfill.busy.has(l.lineId) ?? false;
          const set = (status: FulfillmentStatus) =>
            actions?.fulfill.set(txn, [{ lineId: l.lineId, status, from: l.fulfillmentStatus }]);
          return (
            <Table.Tr key={l.lineId}>
              <Table.Td>
                <Text size="sm" fw={500}>
                  {l.name}
                </Text>
                <Text size="xs" c="dimmed">
                  {formatMoney(l.price, txn.currency)} each · {l.group}
                </Text>
              </Table.Td>
              <Table.Td ta="right">
                {l.quantity}
                {deliveryNote(l) && (
                  <Text size="xs" c="dimmed">
                    {deliveryNote(l)}
                  </Text>
                )}
              </Table.Td>
              <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                {formatMoney(l.price * l.quantity, txn.currency)}
              </Table.Td>
              <Table.Td>
                <StatusBadge status={l.fulfillmentStatus} />
                {l.fulfillmentStatus !== 'PENDING' && (
                  <Text size="xs" c="dimmed" mt={2}>
                    {l.updatedByName || 'unknown'}, {formatWhen(l.updatedAt, tz)}
                  </Text>
                )}
              </Table.Td>
              {actions && (
                <Table.Td>
                  {l.fulfillmentStatus === 'PENDING' ? (
                    l.shortfall ? (
                      <Text size="xs" c="dimmed">
                        Close requested
                      </Text>
                    ) : (
                      <PendingLineActions line={l} busy={busy} onSet={(s) => (s === 'FAILED' ? actions.onShort(l) : set(s))} />
                    )
                  ) : l.shortQty === 0 && canCorrectLine(l, actions.userId, actions.canEdit, actions.now) ? (
                    <CorrectionMenu line={l} busy={busy} onSet={set} allowFailed={actions.canSettle} />
                  ) : null}
                </Table.Td>
              )}
            </Table.Tr>
          );
        })}
      </Table.Tbody>
      <Table.Tfoot>
        <Table.Tr>
          <Table.Th colSpan={2}>Total</Table.Th>
          <Table.Th ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
            {formatMoney(txn.total, txn.currency)}
          </Table.Th>
          <Table.Th colSpan={actions ? 2 : 1} />
        </Table.Tr>
        {txn.creditApplied > 0 && (
          <Table.Tr>
            <Table.Td colSpan={2}>Paid with credit</Table.Td>
            <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
              {formatMoney(txn.creditApplied, txn.currency)}
            </Table.Td>
            <Table.Td colSpan={actions ? 2 : 1} />
          </Table.Tr>
        )}
        {txn.total - txn.creditApplied > 0 && (
          <Table.Tr>
            <Table.Td colSpan={2}>
              {txn.paymentMethod ? `Paid by ${PAYMENT_LABELS[txn.paymentMethod]}` : 'Paid (method not recorded)'}
            </Table.Td>
            <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
              {formatMoney(txn.total - txn.creditApplied, txn.currency)}
            </Table.Td>
            <Table.Td colSpan={actions ? 2 : 1} />
          </Table.Tr>
        )}
      </Table.Tfoot>
    </Table>
  );
}

interface DraftLine {
  key: string;
  lineId?: string;
  itemId?: string;
  name: string;
  price: number;
  quantity: number;
  status: FulfillmentStatus;
}

function EditTransaction({ txn, onDone, onReload }: { txn: Transaction; onDone: () => void; onReload: () => void }) {
  const { can } = useAuth();
  const update = useUpdateTransaction();
  const items = useItemList({ search: '', group: '' });
  const [customer, setCustomer] = useState<CustomerRef | null>(txn.customer);
  const [lines, setLines] = useState<DraftLine[]>(() =>
    txn.lineItems.map((l) => ({
      key: l.lineId,
      lineId: l.lineId,
      name: l.name,
      price: l.price,
      quantity: l.quantity,
      status: l.fulfillmentStatus,
    })),
  );
  const [method, setMethod] = useState<PaymentMethod | null>(txn.paymentMethod ?? null);
  const [error, setError] = useState<{ message: string; stale?: boolean } | null>(null);

  const itemOptions = useMemo(
    () => (items.data?.pages.flatMap((p) => p.items) ?? []).map((it) => ({ value: it.id, label: it.name, item: it })),
    [items.data],
  );
  const total = lines.reduce((s, l) => s + l.price * l.quantity, 0);
  // The method covers what the customer paid beyond their credit. An order
  // paid entirely with credit needs one once it grows.
  const toPay = total - txn.creditApplied;
  const needsMethod = toPay > 0 && txn.total - txn.creditApplied === 0;

  const save = () => {
    if (!customer) {
      setError({ message: 'Choose a customer.' });
      return;
    }
    if (needsMethod && !method) {
      setError({ message: 'Choose how the customer paid the extra.' });
      return;
    }
    const edit: TransactionEdit = {
      version: txn.version,
      lines: lines.map((l): LineEdit =>
        l.lineId ? { lineId: l.lineId, quantity: l.quantity } : { itemId: l.itemId!, quantity: l.quantity },
      ),
    };
    if (customer.id !== txn.customer.id) edit.customerId = customer.id;
    if (toPay > 0 && method && method !== txn.paymentMethod) edit.paymentMethod = method;
    setError(null);
    update.mutate(
      { id: txn.id, edit },
      {
        onSuccess: (saved) => {
          notifications.show({
            color: 'teal',
            message: saved.version === txn.version ? 'No changes to save' : 'Transaction updated',
          });
          onDone();
        },
        onError: (err) => {
          if (isApiError(err, 409) && err.details.currentVersion !== undefined) {
            setError({ message: 'Someone else changed this transaction while you were editing.', stale: true });
          } else if (isApiError(err)) {
            const fieldMsgs = Object.values(err.fields);
            setError({ message: fieldMsgs.length > 0 ? fieldMsgs.join('. ') : err.message });
          } else {
            setError({ message: 'Could not save. Please try again.' });
          }
        },
      },
    );
  };

  return (
    <Stack>
      <Title order={3} size="h5">
        Edit transaction
      </Title>
      <CustomerSelect value={customer} onChange={setCustomer} canCreate={can('customers:create')} />
      <Stack gap="xs">
        {lines.map((l) => {
          const locked = l.status !== 'PENDING';
          return (
            <Group key={l.key} wrap="nowrap" gap="xs">
              <Stack gap={0} style={{ flex: 1, minWidth: 0 }}>
                <Text size="sm" fw={500} truncate>
                  {l.name}
                  {!l.lineId && (
                    <Text span size="xs" c="dimmed">
                      {' '}
                      (new)
                    </Text>
                  )}
                </Text>
                <Text size="xs" c="dimmed">
                  {formatMoney(l.price, txn.currency)} each
                </Text>
              </Stack>
              {locked ? (
                <Tooltip label={`${l.status.toLowerCase()} lines can't be changed`}>
                  <Group gap={4} wrap="nowrap" w={96 + 34} justify="flex-end" tabIndex={0}>
                    <Text size="sm">×{l.quantity}</Text>
                    <IconLock size={16} aria-label={`${l.name} is ${l.status.toLowerCase()} and locked`} />
                  </Group>
                </Tooltip>
              ) : (
                <>
                  <QuantitySelect
                    label={`Quantity of ${l.name}`}
                    value={l.quantity}
                    // The order was paid in full, so a saved line can only go up.
                    min={l.lineId ? (txn.lineItems.find((x) => x.lineId === l.lineId)?.quantity ?? 1) : 1}
                    onChange={(q) => setLines((ls) => ls.map((x) => (x.key === l.key ? { ...x, quantity: q } : x)))}
                  />
                  {l.lineId ? (
                    <div style={{ width: 28 }} />
                  ) : (
                    <ActionIcon
                      variant="subtle"
                      color="pamsSlate"
                      aria-label={`Remove ${l.name}`}
                      onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
                    >
                      <IconX size={16} />
                    </ActionIcon>
                  )}
                </>
              )}
            </Group>
          );
        })}
      </Stack>
      <Text size="sm" c="dimmed">
        The sale was paid in full, so quantities can only go up and items can be added. To drop something that wasn't
        delivered, close it as short; the customer is credited.
      </Text>
      <Select
        label="Add an item"
        placeholder="Search items"
        searchable
        data={itemOptions}
        value={null}
        onChange={(id) => {
          const opt = itemOptions.find((o) => o.value === id);
          if (!opt) return;
          setLines((ls) => [
            ...ls,
            {
              key: `new-${crypto.randomUUID()}`,
              itemId: opt.item.id,
              name: opt.item.name,
              price: opt.item.price,
              quantity: 1,
              status: 'PENDING',
            },
          ]);
        }}
        nothingFoundMessage="No matching items"
      />
      <Group justify="space-between">
        <Text fw={600}>New total</Text>
        <Text fw={700} style={{ fontVariantNumeric: 'tabular-nums' }}>
          {formatMoney(total, txn.currency)}
        </Text>
      </Group>
      {toPay > 0 && (
        <PaymentMethodPicker
          value={method}
          onChange={setMethod}
          description={
            needsMethod
              ? `Credit covered the order; ${formatMoney(toPay, txn.currency)} is now to pay.`
              : txn.creditApplied > 0
                ? `For the ${formatMoney(toPay, txn.currency)} not paid with credit. Change it only to correct a mistake.`
                : 'Change it only to correct a mistake.'
          }
        />
      )}
      {error && (
        <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
          {error.message}
          {error.stale && (
            <Button
              size="xs"
              variant="default"
              mt="xs"
              display="block"
              onClick={() => {
                onReload();
                onDone();
              }}
            >
              Reload the latest version
            </Button>
          )}
        </Alert>
      )}
      <Group justify="flex-end">
        <Button variant="default" onClick={onDone}>
          Cancel
        </Button>
        <Button onClick={save} loading={update.isPending} disabled={lines.length === 0}>
          Save changes
        </Button>
      </Group>
      {lines.length === 0 && (
        <Text size="sm" c="dimmed" ta="right">
          A transaction needs at least one item. To cancel it, deprecate it instead.
        </Text>
      )}
    </Stack>
  );
}

function DeprecateModal({ txn, onClose }: { txn: Transaction; onClose: () => void }) {
  const deprecate = useDeprecateTransaction();
  const [reason, setReason] = useState('');
  const [error, setError] = useState<string | null>(null);
  const submit = () => {
    if (reason.trim().length < 3) {
      setError('Give a reason (at least 3 characters).');
      return;
    }
    deprecate.mutate(
      { id: txn.id, reason: reason.trim() },
      {
        onSuccess: () => {
          notifications.show({ color: 'teal', message: 'Transaction deprecated' });
          onClose();
        },
        onError: (err) => setError(isApiError(err) ? err.message : 'Could not deprecate. Please try again.'),
      },
    );
  };
  return (
    <Modal opened onClose={onClose} title="Deprecate transaction?">
      <Stack>
        <Text size="sm">
          The sale to {txn.customer.displayName} ({formatMoney(txn.total, txn.currency)}) will be hidden from lists and
          left out of reports. It is kept for the audit trail and can't be edited afterwards.
        </Text>
        <Textarea
          label="Reason"
          required
          rows={3}
          maxLength={500}
          data-autofocus
          value={reason}
          onChange={(e) => {
            setReason(e.currentTarget.value);
            setError(null);
          }}
          error={error}
        />
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>
            Cancel
          </Button>
          <Button color="red.9" onClick={submit} loading={deprecate.isPending}>
            Deprecate
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}

// Wording for a transaction's own history.
const TXN_ACTION_LABELS: Partial<Record<AuditAction, string>> = {
  create: 'Recorded',
  update: 'Edited',
  deprecate: 'Deprecated',
  delete: 'Deleted',
};

function History({ txnId, tz }: { txnId: string; tz: string }) {
  const audit = useAuditTrail('transaction', txnId, true);
  const entries = audit.data?.items ?? [];
  return (
    <Stack gap="xs">
      <Divider />
      <Title order={3} size="h5">
        History
      </Title>
      {audit.isPending ? (
        <Loader size="sm" aria-label="Loading history" />
      ) : entries.length === 0 ? (
        <Text size="sm" c="dimmed">
          No history recorded.
        </Text>
      ) : (
        <Timeline bulletSize={12} lineWidth={2}>
          {entries.map((e) => (
            <Timeline.Item key={e.id} title={`${TXN_ACTION_LABELS[e.action] ?? ACTION_LABELS[e.action] ?? e.action} by ${e.actorName || 'unknown'}`}>
              <Text size="sm">{e.summary}</Text>
              <Text size="xs" c="dimmed">
                {formatDateTime(e.at, tz)}
              </Text>
            </Timeline.Item>
          ))}
        </Timeline>
      )}
    </Stack>
  );
}
