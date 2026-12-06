import { Anchor, Button, Center, Group, Loader, Select, Stack, Switch, Table, Text } from '@mantine/core';
import { DatePickerInput, type DatesRangeValue } from '@mantine/dates';
import { useState } from 'react';
import { useTransactionList, type TransactionFilter } from '../../api/transactions';
import type { Transaction } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { TransactionStatus } from '../../components/StatusBadge';
import { addDays, formatDateTime, todayIn } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { paidBySummary } from '../../lib/payments';
import { TransactionDrawer } from './TransactionDrawer';

const STATUS_OPTIONS = [
  { value: '', label: 'Any status' },
  { value: 'PENDING', label: 'Has pending items' },
  { value: 'FULFILLED', label: 'Has fulfilled items' },
  { value: 'FAILED', label: 'Has failed items' },
];

const PAYMENT_OPTIONS = [
  { value: '', label: 'Any way' },
  { value: 'CASH', label: 'Cash' },
  { value: 'UPI', label: 'UPI' },
  { value: 'CREDIT', label: 'Used customer credit' },
];

/** "Espresso ×2, Croissant" */
export function describeItems(t: Pick<Transaction, 'lineItems'>): string {
  return t.lineItems.map((l) => (l.quantity > 1 ? `${l.name} ×${l.quantity}` : l.name)).join(', ');
}

export default function TransactionsPage() {
  const { profile } = useAuth();
  const tz = profile?.org?.timezone ?? 'UTC';
  const today = todayIn(tz);
  const [range, setRange] = useState<DatesRangeValue<string>>([today, today]);
  const [status, setStatus] = useState<TransactionFilter['status']>('');
  const [payment, setPayment] = useState<TransactionFilter['payment']>('');
  const [showDeprecated, setShowDeprecated] = useState(false);
  const [openId, setOpenId] = useState<string | null>(null);

  // While the second date is being picked the range is half-open; keep
  // querying the single picked day until it is complete.
  const [start, end] = [range[0] ?? '', range[1] ?? range[0] ?? ''];
  const filter: TransactionFilter = { start, end, status, payment, deprecated: showDeprecated ? 'include' : '' };
  const list = useTransactionList(filter);
  const rows = list.data?.pages.flatMap((p) => p.items) ?? [];
  const openRow = rows.find((t) => t.id === openId);

  return (
    <Stack>
      <PageHeader title="Transactions" />
      <Group gap="sm" align="flex-end">
        <DatePickerInput
          type="range"
          label="Dates"
          value={range}
          onChange={setRange}
          allowSingleDateInRange
          maxDate={today}
          valueFormat="D MMM YYYY"
          presets={[
            { value: [today, today], label: 'Today' },
            { value: [addDays(today, -1), addDays(today, -1)], label: 'Yesterday' },
            { value: [addDays(today, -6), today], label: 'Last 7 days' },
            { value: [addDays(today, -29), today], label: 'Last 30 days' },
          ]}
          w={{ base: '100%', xs: 260 }}
        />
        <Select
          label="Status"
          data={STATUS_OPTIONS}
          value={status}
          onChange={(v) => setStatus((v ?? '') as TransactionFilter['status'])}
          allowDeselect={false}
          w={{ base: '100%', xs: 200 }}
        />
        <Select
          label="Paid by"
          data={PAYMENT_OPTIONS}
          value={payment}
          onChange={(v) => setPayment((v ?? '') as TransactionFilter['payment'])}
          allowDeselect={false}
          w={{ base: '100%', xs: 200 }}
        />
        <Switch
          label="Show deprecated"
          checked={showDeprecated}
          onChange={(e) => setShowDeprecated(e.currentTarget.checked)}
          mb={8}
        />
      </Group>

      {list.isError ? (
        <LoadError what="transactions" onRetry={() => void list.refetch()} />
      ) : list.isPending ? (
        <Center py="xl">
          <Loader aria-label="Loading transactions" />
        </Center>
      ) : rows.length === 0 ? (
        <Text c="dimmed" py="lg">
          No transactions match these filters.
        </Text>
      ) : (
        <Table.ScrollContainer minWidth={720}>
          <Table verticalSpacing="sm" highlightOnHover bg="var(--mantine-color-white)">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Time</Table.Th>
                <Table.Th>Customer</Table.Th>
                <Table.Th>Items</Table.Th>
                <Table.Th>Paid by</Table.Th>
                <Table.Th ta="right">Total</Table.Th>
                <Table.Th>Status</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((t) => (
                <Table.Tr
                  key={t.id}
                  onClick={() => setOpenId(t.id)}
                  style={{ cursor: 'pointer', opacity: t.deprecated ? 0.7 : 1 }}
                >
                  <Table.Td style={{ whiteSpace: 'nowrap' }}>{formatDateTime(t.createdAt, tz)}</Table.Td>
                  <Table.Td>
                    {/* The button makes each row reachable by keyboard. */}
                    <Anchor
                      component="button"
                      type="button"
                      fw={500}
                      onClick={(e) => {
                        e.stopPropagation();
                        setOpenId(t.id);
                      }}
                    >
                      {t.customer.displayName}
                    </Anchor>
                  </Table.Td>
                  <Table.Td>
                    <Text size="sm" lineClamp={2}>
                      {describeItems(t)}
                    </Text>
                  </Table.Td>
                  <Table.Td style={{ whiteSpace: 'nowrap' }}>{paidBySummary(t)}</Table.Td>
                  <Table.Td ta="right" style={{ fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' }}>
                    {formatMoney(t.total, t.currency)}
                  </Table.Td>
                  <Table.Td>
                    <TransactionStatus txn={t} />
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}

      {list.hasNextPage && (
        <Button variant="default" onClick={() => void list.fetchNextPage()} loading={list.isFetchingNextPage} mx="auto">
          Load more
        </Button>
      )}

      <TransactionDrawer id={openId} initial={openRow} onClose={() => setOpenId(null)} />
    </Stack>
  );
}
