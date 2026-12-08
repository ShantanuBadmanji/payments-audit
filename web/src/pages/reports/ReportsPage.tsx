import { Alert, Button, Card, Center, Grid, Group, Loader, SegmentedControl, SimpleGrid, Stack, Table, Text, Title } from '@mantine/core';
import { DatePickerInput, type DatesRangeValue } from '@mantine/dates';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle, IconFileSpreadsheet, IconRefresh } from '@tabler/icons-react';
import { useId, useState } from 'react';
import { isApiError } from '../../api/client';
import { downloadReport, useReport, type Amounts, type CurrencySummary, type GroupBy, type ReportParams } from '../../api/reports';
import { useAuth } from '../../auth/useAuth';
import { PageHeader } from '../../components/PageHeader';
import { PaymentSplit } from '../../components/charts/PaymentSplit';
import { SalesByGroup, SalesOverTime } from '../../components/charts/SalesCharts';
import { StatTile } from '../../components/charts/StatTile';
import { StatusSplit } from '../../components/charts/StatusSplit';
import { addDays, todayIn } from '../../lib/dates';
import { formatCount, formatMoney } from '../../lib/money';
import { PAYMENT_LABELS, type PaymentSource } from '../../lib/payments';
import { breakdownLabels, GROUP_BY_OPTIONS, periodLabel, rowName } from '../../lib/reports';

const num = { fontVariantNumeric: 'tabular-nums' } as const;

function sameParams(a: ReportParams, b: ReportParams) {
  return a.start === b.start && a.end === b.end && a.groupBy === b.groupBy;
}

export default function ReportsPage() {
  const { profile } = useAuth();
  const tz = profile?.org?.timezone ?? 'UTC';
  const today = todayIn(tz);
  const [range, setRange] = useState<DatesRangeValue<string>>([today, today]);
  const [groupBy, setGroupBy] = useState<GroupBy>('item');
  // The report shown; the inputs above apply when "Generate" is pressed.
  const [applied, setApplied] = useState<ReportParams>({ start: today, end: today, groupBy: 'item' });
  const [exporting, setExporting] = useState(false);
  const report = useReport(applied);
  const groupById = useId();

  const draft: ReportParams | null = range[0] ? { start: range[0], end: range[1] ?? range[0], groupBy } : null;
  const changed = draft !== null && !sameParams(draft, applied);

  const generate = () => {
    if (!draft) return;
    if (changed) setApplied(draft);
    else void report.refetch();
  };
  const exportReport = () => {
    setExporting(true);
    downloadReport(applied)
      .then((name) => notifications.show({ color: 'teal', title: 'Report downloaded', message: name }))
      .catch((err: unknown) =>
        notifications.show({
          color: 'red',
          title: "Couldn't export the report",
          message: isApiError(err) ? (Object.values(err.fields)[0] ?? err.message) : 'Check your connection and try again.',
        }),
      )
      .finally(() => setExporting(false));
  };

  const firstOfMonth = `${today.slice(0, 8)}01`;
  const lastMonthEnd = addDays(firstOfMonth, -1);
  const data = report.data;

  return (
    <Stack>
      <PageHeader
        title="Reports"
        actions={
          <Button
            variant="default"
            leftSection={<IconFileSpreadsheet size={18} />}
            onClick={exportReport}
            loading={exporting}
            disabled={!data || report.isError}
          >
            Export to Excel
          </Button>
        }
      />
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
            { value: [firstOfMonth, today], label: 'This month' },
            { value: [`${lastMonthEnd.slice(0, 8)}01`, lastMonthEnd], label: 'Last month' },
          ]}
          w={{ base: '100%', xs: 260 }}
        />
        <Stack gap={4}>
          <Text size="sm" fw={500} id={groupById}>
            Break down by
          </Text>
          <SegmentedControl
            value={groupBy}
            onChange={(v) => setGroupBy(v as GroupBy)}
            data={GROUP_BY_OPTIONS}
            aria-labelledby={groupById}
          />
        </Stack>
        <Button leftSection={<IconRefresh size={18} />} onClick={generate} disabled={!draft} variant={changed ? 'filled' : 'default'}>
          Generate
        </Button>
      </Group>

      {report.isError ? (
        <Alert color="red" icon={<IconAlertCircle size={18} />} title="Couldn't generate the report" role="alert">
          {isApiError(report.error) ? (Object.values(report.error.fields)[0] ?? report.error.message) : 'Please try again.'}
        </Alert>
      ) : !data ? (
        <Center py="xl">
          <Loader aria-label="Loading report" />
        </Center>
      ) : (
        // While a new report loads, the previous one stays, dimmed.
        <Stack style={{ opacity: report.isPlaceholderData ? 0.55 : 1, transition: 'opacity 120ms' }} aria-busy={report.isFetching}>
          <Text size="sm" c="dimmed">
            {periodLabel(data.start, data.end)} · {data.timezone} · deprecated transactions are excluded
            {changed && ' · press Generate to apply your changes'}
          </Text>
          {data.currencies.length === 0 ? (
            <Card padding="lg">
              <Text c="dimmed">No sales in this period.</Text>
            </Card>
          ) : (
            data.currencies.map((c) => (
              <CurrencyReport key={c.currency} summary={c} groupBy={data.groupBy} titled={data.currencies.length > 1} />
            ))
          )}
        </Stack>
      )}
    </Stack>
  );
}

function CurrencyReport({ summary: c, groupBy, titled }: { summary: CurrencySummary; groupBy: GroupBy; titled: boolean }) {
  const days = c.days ?? [];
  return (
    <Stack gap="md">
      {titled && (
        <Title order={2} size="h4">
          Sales in {c.currency}
        </Title>
      )}
      <SimpleGrid cols={{ base: 2, md: 4 }} spacing="md">
        <StatTile label="Total sales" value={formatMoney(c.total, c.currency)} />
        <StatTile label="Transactions" value={formatCount(c.transactions)} />
        <StatTile label="Items sold" value={formatCount(c.quantity)} />
        <StatTile
          label="Average sale"
          value={formatMoney(c.transactions > 0 ? Math.round(c.total / c.transactions) : 0, c.currency)}
        />
      </SimpleGrid>
      <SimpleGrid cols={{ base: 1, md: 2 }} spacing="md">
        <PaymentSplit payments={c.payments} currency={c.currency} total={c.total} />
        <Card padding="md" component="section" aria-label={`Fulfillment status, ${c.currency}`}>
          <Title order={3} size="h5" mb="sm">
            By fulfillment status
          </Title>
          <StatusSplit amounts={c} currency={c.currency} />
        </Card>
      </SimpleGrid>
      <Grid gap="md">
        <Grid.Col span={{ base: 12, lg: days.length > 1 ? 5 : 12 }}>
          <SalesByGroup groups={c.groups} currency={c.currency} groupBy={groupBy} total={c.total} />
        </Grid.Col>
        {days.length > 1 && (
          <Grid.Col span={{ base: 12, lg: 7 }}>
            <SalesOverTime days={days} currency={c.currency} />
          </Grid.Col>
        )}
      </Grid>
      <GroupTable summary={c} groupBy={groupBy} />
    </Stack>
  );
}

type Columns = 'fulfillment' | 'payment';

function GroupTable({ summary: c, groupBy }: { summary: CurrencySummary; groupBy: GroupBy }) {
  const [columns, setColumns] = useState<Columns>('fulfillment');
  const columnsId = useId();
  const money = (v: number) => formatMoney(v, c.currency);
  const { column: label, all } = breakdownLabels(groupBy);
  const byItem = groupBy === 'item';
  // A column per payment source this currency used: every method, plus
  // credit and unrecorded payments when there are any.
  const sources: PaymentSource[] = c.payments.map((p) => p.method);
  const figures: { label: string; value: (a: Amounts) => number }[] =
    columns === 'fulfillment'
      ? [
          { label: 'Fulfilled', value: (a) => a.fulfilled },
          { label: 'Pending', value: (a) => a.pending },
          { label: 'Failed', value: (a) => a.failed },
        ]
      : sources.map((src) => ({ label: PAYMENT_LABELS[src], value: (a: Amounts) => a.paidWith[src] ?? 0 }));
  const cells = (a: Amounts, Cell: typeof Table.Td | typeof Table.Th) => (
    <>
      <Cell ta="right" style={num}>
        {formatCount(a.transactions)}
      </Cell>
      <Cell ta="right" style={num}>
        {formatCount(a.quantity)}
      </Cell>
      <Cell ta="right" style={num}>
        {money(a.total)}
      </Cell>
      {figures.map((f) => (
        <Cell key={f.label} ta="right" style={num}>
          {money(f.value(a))}
        </Cell>
      ))}
    </>
  );
  return (
    <Card padding="md" component="section" aria-label={`Totals by ${label.toLowerCase()}, ${c.currency}`}>
      <Group justify="space-between" align="flex-start" mb="sm">
        <Title order={3} size="h5">
          Totals by {label.toLowerCase()}
        </Title>
        <Group gap="xs">
          <Text size="xs" c="dimmed" id={columnsId}>
            Show
          </Text>
          <SegmentedControl
            size="xs"
            value={columns}
            onChange={(v) => setColumns(v as Columns)}
            data={[
              { value: 'fulfillment', label: 'Fulfillment' },
              { value: 'payment', label: 'Payment' },
            ]}
            aria-labelledby={columnsId}
          />
        </Group>
      </Group>
      <Table.ScrollContainer minWidth={byItem ? 760 : 640}>
        <Table striped verticalSpacing="xs">
          <Table.Thead>
            <Table.Tr>
              <Table.Th>{label}</Table.Th>
              {byItem && <Table.Th>Group</Table.Th>}
              <Table.Th ta="right">Transactions</Table.Th>
              <Table.Th ta="right">Quantity</Table.Th>
              <Table.Th ta="right">Total</Table.Th>
              {figures.map((f) => (
                <Table.Th key={f.label} ta="right">
                  {f.label}
                </Table.Th>
              ))}
            </Table.Tr>
          </Table.Thead>
          <Table.Tbody>
            {c.groups.map((g) => (
              <Table.Tr key={g.key}>
                <Table.Td>{rowName(g, groupBy)}</Table.Td>
                {byItem && <Table.Td>{g.group}</Table.Td>}
                {cells(g, Table.Td)}
              </Table.Tr>
            ))}
          </Table.Tbody>
          <Table.Tfoot>
            <Table.Tr>
              <Table.Th>{all}</Table.Th>
              {byItem && <Table.Th />}
              {cells(c, Table.Th)}
            </Table.Tr>
          </Table.Tfoot>
        </Table>
      </Table.ScrollContainer>
      {groupBy === 'tags' && (
        <Text size="xs" c="dimmed" mt="xs">
          A line with several tags counts under each of them, so the rows can add up to more than the total.
        </Text>
      )}
      {columns === 'payment' && c.payments.some((p) => p.method === 'CREDIT') && (
        <Text size="xs" c="dimmed" mt="xs">
          Credit used on an order is split across its items in proportion to their value.
        </Text>
      )}
    </Card>
  );
}
