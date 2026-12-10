import { Button, Center, Grid, Group, Loader, SegmentedControl, SimpleGrid, Stack, Text, Title } from '@mantine/core';
import { IconReportAnalytics } from '@tabler/icons-react';
import { useId, useState } from 'react';
import { Link } from 'react-router';
import {
  useDashboardChart,
  useDashboardSummary,
  type DashboardCurrency,
  type DashboardRange,
  type GroupBy,
} from '../../api/reports';
import { useAuth } from '../../auth/useAuth';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { PaymentSplit } from '../../components/charts/PaymentSplit';
import { SalesByGroup, SalesOverTime } from '../../components/charts/SalesCharts';
import { StatTile, type Comparison } from '../../components/charts/StatTile';
import { formatTime } from '../../lib/dates';
import { formatCount, formatMoney } from '../../lib/money';
import { GROUP_BY_OPTIONS, periodLabel } from '../../lib/reports';

const RANGES = [
  { value: 'today', label: 'Today' },
  { value: '7d', label: 'Last 7 days' },
  { value: '30d', label: 'Last 30 days' },
];

type Period = Pick<Comparison, 'period' | 'within'>;

/** What each range is compared with. Today is compared with yesterday up to the same time. */
const PERIODS: Record<DashboardRange, Period> = {
  today: { period: 'same time yesterday', within: 'by this time yesterday' },
  '7d': { period: 'previous 7 days' },
  '30d': { period: 'previous 30 days' },
};

const average = (total: number, count: number) => (count > 0 ? Math.round(total / count) : 0);

export default function DashboardPage() {
  const { can } = useAuth();
  const [range, setRange] = useState<DashboardRange>('7d');
  const [groupBy, setGroupBy] = useState<GroupBy>('item');
  const summary = useDashboardSummary(range, groupBy);
  // A single day has nothing to plot per day, so today skips that chart.
  const perDay = range !== 'today';
  const chart = useDashboardChart(range, perDay);
  const rangeId = useId();
  const groupId = useId();
  const s = summary.data;
  const period = PERIODS[range];
  const refreshing = summary.isPlaceholderData || (perDay && chart.isPlaceholderData);

  return (
    <Stack>
      <PageHeader
        title="Dashboard"
        actions={
          can('reports:read') && (
            <Button component={Link} to="/reports" variant="default" leftSection={<IconReportAnalytics size={18} />}>
              Reports
            </Button>
          )
        }
      />
      {/* One filter row scopes everything below it. */}
      <Group gap="lg" align="flex-end">
        <Stack gap={4}>
          <Text size="sm" fw={500} id={rangeId}>
            Period
          </Text>
          <SegmentedControl value={range} onChange={(v) => setRange(v as DashboardRange)} data={RANGES} aria-labelledby={rangeId} />
        </Stack>
        <Stack gap={4}>
          <Text size="sm" fw={500} id={groupId}>
            Break down by
          </Text>
          <SegmentedControl value={groupBy} onChange={(v) => setGroupBy(v as GroupBy)} data={GROUP_BY_OPTIONS} aria-labelledby={groupId} />
        </Stack>
      </Group>

      {summary.isError ? (
        <LoadError what="the dashboard" onRetry={() => void summary.refetch()} />
      ) : !s ? (
        <Center py="xl">
          <Loader aria-label="Loading dashboard" />
        </Center>
      ) : (
        <Stack style={{ opacity: refreshing ? 0.55 : 1, transition: 'opacity 120ms' }} aria-busy={summary.isFetching || chart.isFetching}>
          <Text size="sm" c="dimmed">
            {periodLabel(s.start, s.end)} · {s.timezone} · compared with {periodLabel(s.previousStart, s.previousEnd)}
            {s.previousUntil && ` up to ${formatTime(s.previousUntil, s.timezone)}`}
          </Text>
          {s.currencies.length === 0 ? (
            <>
              <SimpleGrid cols={{ base: 2, md: 4 }} spacing="md">
                <StatTile label="Sales" value="None yet" note={`No sales in this period or ${period.within ?? `the ${period.period}`}.`} />
                <PendingTile count={s.pendingOrders} />
              </SimpleGrid>
              {perDay && chart.data?.series[0] && (
                <SalesOverTime days={chart.data.series[0].days} currency={chart.data.series[0].currency} />
              )}
            </>
          ) : (
            s.currencies.map((c, i) => (
              <CurrencySection
                key={c.currency}
                c={c}
                titled={s.currencies.length > 1}
                period={period}
                groupBy={s.groupBy}
                pendingOrders={i === 0 ? s.pendingOrders : undefined}
                perDay={perDay}
                days={chart.data?.series.find((x) => x.currency === c.currency)?.days}
                chartError={chart.isError}
              />
            ))
          )}
        </Stack>
      )}
    </Stack>
  );
}

function PendingTile({ count }: { count: number }) {
  return <StatTile label="Pending orders" value={formatCount(count)} note="Items still to hand over, any day" />;
}

function CurrencySection({
  c,
  titled,
  period,
  groupBy,
  pendingOrders,
  perDay,
  days,
  chartError,
}: {
  c: DashboardCurrency;
  titled: boolean;
  period: Period;
  groupBy: GroupBy;
  pendingOrders?: number;
  perDay: boolean;
  days?: { date: string; transactions: number; total: number }[];
  chartError: boolean;
}) {
  return (
    <Stack gap="md">
      {titled && (
        <Title order={2} size="h4">
          Sales in {c.currency}
        </Title>
      )}
      <SimpleGrid cols={{ base: 2, md: 4 }} spacing="md">
        <StatTile
          label="Sales"
          value={formatMoney(c.total, c.currency)}
          compare={{ current: c.total, previous: c.previous.total, ...period }}
        />
        <StatTile
          label="Transactions"
          value={formatCount(c.transactions)}
          compare={{ current: c.transactions, previous: c.previous.transactions, ...period }}
        />
        <StatTile
          label="Average sale"
          value={formatMoney(average(c.total, c.transactions), c.currency)}
          compare={{
            current: average(c.total, c.transactions),
            previous: average(c.previous.total, c.previous.transactions),
            ...period,
          }}
        />
        {pendingOrders !== undefined && <PendingTile count={pendingOrders} />}
      </SimpleGrid>
      <PaymentSplit payments={c.payments} currency={c.currency} total={c.total} />
      <Grid gap="md">
        {perDay && (
          <Grid.Col span={{ base: 12, lg: 7 }}>
            {days ? (
              <SalesOverTime days={days} currency={c.currency} />
            ) : chartError ? (
              <Text size="sm" c="dimmed">
                Couldn't load sales per day.
              </Text>
            ) : (
              <Center py="xl">
                <Loader size="sm" aria-label="Loading sales per day" />
              </Center>
            )}
          </Grid.Col>
        )}
        <Grid.Col span={{ base: 12, lg: perDay ? 5 : 12 }}>
          <SalesByGroup groups={c.groups} currency={c.currency} groupBy={groupBy} total={c.total} />
        </Grid.Col>
      </Grid>
    </Stack>
  );
}
