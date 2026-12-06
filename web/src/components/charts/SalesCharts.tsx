import { AreaChart, BarChart } from '@mantine/charts';
import { Table, Text } from '@mantine/core';
import type { DaySales, GroupBy, GroupRow } from '../../api/reports';
import { formatCount, formatMajor, formatMajorCompact, formatMoney, toMajor } from '../../lib/money';
import { ChartCard } from './ChartCard';

// One series per chart, in the brand teal (validated: inside the lightness
// band, above the chroma floor, 3.3:1 on white). Different currencies get
// separate charts; they never share an axis.
const SERIES_COLOR = 'var(--color-primary)';
const GRID_COLOR = 'gray.2';
const MAX_BARS = 10;

const num = { fontVariantNumeric: 'tabular-nums' } as const;

/** "6 Dec" for a YYYY-MM-DD calendar date. */
function shortDate(date: string): string {
  return new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', timeZone: 'UTC' }).format(
    new Date(`${date}T00:00:00Z`),
  );
}

export function groupName(key: string, groupBy: GroupBy): string {
  return key === '' && groupBy === 'tags' ? 'Untagged' : key;
}

/** Sales per day as an area chart, with a table twin. */
export function SalesOverTime({ days, currency, title = 'Sales per day' }: { days: DaySales[]; currency: string; title?: string }) {
  const data = days.map((d) => ({ label: shortDate(d.date), total: toMajor(d.total, currency) }));
  const best = days.reduce<DaySales | null>((b, d) => (!b || d.total > b.total ? d : b), null);
  const sum = days.reduce((s, d) => s + d.total, 0);
  const summary =
    best && best.total > 0
      ? `${formatMoney(sum, currency)} in total; best day ${shortDate(best.date)} with ${formatMoney(best.total, currency)}`
      : 'No sales in this period';
  return (
    <ChartCard
      title={title}
      subtitle={`${currency} · ${summary}`}
      chart={
        <div role="img" aria-label={`${title} from ${data[0]?.label} to ${data.at(-1)?.label}: ${summary}`}>
          <AreaChart
            h={240}
            data={data}
            dataKey="label"
            series={[{ name: 'total', label: 'Sales', color: SERIES_COLOR }]}
            curveType="linear"
            strokeWidth={2}
            withGradient={false}
            fillOpacity={0.1}
            withDots={data.length <= 7}
            dotProps={{ r: 4, strokeWidth: 2, stroke: 'var(--mantine-color-white)' }}
            activeDotProps={{ r: 5, strokeWidth: 2, stroke: 'var(--mantine-color-white)' }}
            gridAxis="y"
            gridColor={GRID_COLOR}
            strokeDasharray="0"
            tickLine="none"
            valueFormatter={(v) => formatMajor(v, currency)}
            yAxisProps={{ width: 64, tickFormatter: (v: number) => formatMajorCompact(v, currency) }}
            tooltipAnimationDuration={0}
          />
        </div>
      }
      table={
        <Table.ScrollContainer minWidth={280} mah={280}>
          <Table striped>
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Date</Table.Th>
                <Table.Th ta="right">Transactions</Table.Th>
                <Table.Th ta="right">Sales</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {days.map((d) => (
                <Table.Tr key={d.date}>
                  <Table.Td>{shortDate(d.date)}</Table.Td>
                  <Table.Td ta="right" style={num}>
                    {formatCount(d.transactions)}
                  </Table.Td>
                  <Table.Td ta="right" style={num}>
                    {formatMoney(d.total, currency)}
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      }
    />
  );
}

/** Sales per group or tag as ranked bars (largest first), with a table twin. */
export function SalesByGroup({
  groups,
  currency,
  groupBy,
  total,
}: {
  groups: GroupRow[];
  currency: string;
  groupBy: GroupBy;
  /** The currency's total, for shares (tag rows can add up to more). */
  total: number;
}) {
  const title = groupBy === 'tags' ? 'Sales by tag' : 'Sales by item group';
  // Groups arrive largest first; fold the tail so the chart stays readable.
  const shown = groups.slice(0, MAX_BARS).map((g) => ({ label: groupName(g.key, groupBy), total: g.total }));
  const rest = groups.slice(MAX_BARS);
  if (rest.length > 0) {
    shown.push({ label: `Other (${rest.length})`, total: rest.reduce((s, g) => s + g.total, 0) });
  }
  const data = shown.map((r) => ({ label: r.label, total: toMajor(r.total, currency) }));
  const share = (v: number) => (total > 0 ? `${Math.round((v / total) * 100)}%` : '–');
  const subtitle =
    groupBy === 'tags' ? `${currency} · lines with several tags count under each` : `${currency} · largest first`;
  return (
    <ChartCard
      title={title}
      subtitle={subtitle}
      chart={
        groups.length === 0 ? (
          <Text size="sm" c="dimmed">
            No sales in this period.
          </Text>
        ) : (
          <div
            role="img"
            aria-label={`${title}: ${shown.map((r) => `${r.label} ${formatMoney(r.total, currency)}`).join(', ')}`}
          >
            <BarChart
              h={Math.max(120, data.length * 36 + 32)}
              data={data}
              dataKey="label"
              orientation="vertical"
              series={[{ name: 'total', label: 'Sales', color: SERIES_COLOR }]}
              maxBarWidth={24}
              barProps={{ radius: [0, 4, 4, 0] }}
              withBarValueLabel
              valueLabelProps={{ position: 'right', formatter: (v) => formatMajorCompact(Number(v), currency) }}
              gridAxis="x"
              gridColor={GRID_COLOR}
              strokeDasharray="0"
              tickLine="none"
              valueFormatter={(v) => formatMajor(v, currency)}
              xAxisProps={{ tickFormatter: (v: number) => formatMajorCompact(v, currency), padding: { right: 48 } }}
              yAxisProps={{ width: 120 }}
              tooltipAnimationDuration={0}
            />
          </div>
        )
      }
      table={
        <Table.ScrollContainer minWidth={320}>
          <Table striped>
            <Table.Thead>
              <Table.Tr>
                <Table.Th>{groupBy === 'tags' ? 'Tag' : 'Item group'}</Table.Th>
                <Table.Th ta="right">Transactions</Table.Th>
                <Table.Th ta="right">Sales</Table.Th>
                <Table.Th ta="right">Share</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {groups.map((g) => (
                <Table.Tr key={g.key}>
                  <Table.Td>{groupName(g.key, groupBy)}</Table.Td>
                  <Table.Td ta="right" style={num}>
                    {formatCount(g.transactions)}
                  </Table.Td>
                  <Table.Td ta="right" style={num}>
                    {formatMoney(g.total, currency)}
                  </Table.Td>
                  <Table.Td ta="right" style={num}>
                    {share(g.total)}
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      }
    />
  );
}
