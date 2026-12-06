import { Box, Card, Group, Stack, Text, Title, Tooltip } from '@mantine/core';
import { useId } from 'react';
import type { PaymentRow } from '../../api/reports';
import { formatCount, formatMoney } from '../../lib/money';
import { PAYMENT_COLORS, PAYMENT_LABELS } from '../../lib/payments';

const num = { fontVariantNumeric: 'tabular-nums' } as const;

/**
 * How customers paid: a thin part-to-whole bar (one segment per payment
 * source, 2px gaps) with every source's amount, share and order count
 * written beside it, so nothing relies on color or hover alone. The parts
 * add up to the total sold.
 */
export function PaymentSplit({ payments, currency, total }: { payments: PaymentRow[]; currency: string; total: number }) {
  const titleId = useId();
  const share = (v: number) => (total > 0 ? Math.round((v / total) * 100) : 0);
  const orders = (n: number) => `${formatCount(n)} ${n === 1 ? 'order' : 'orders'}`;
  const describe = (p: PaymentRow) =>
    `${PAYMENT_LABELS[p.method]} ${formatMoney(p.amount, currency)} (${share(p.amount)}%, ${orders(p.transactions)})`;
  const shown = payments.filter((p) => p.amount > 0);
  return (
    <Card padding="md" component="section" aria-labelledby={titleId}>
      <Stack gap={2} mb="sm">
        <Title order={3} size="h5" id={titleId}>
          How customers paid
        </Title>
        <Text size="xs" c="dimmed">
          {currency} · adds up to the {formatMoney(total, currency)} sold
          {payments.some((p) => p.method === 'CREDIT') && '; customer credit is what earlier undelivered items were worth'}
        </Text>
      </Stack>
      <Stack gap="sm">
        <Box role="img" aria-label={`Paid by: ${payments.map(describe).join(', ')}`} style={{ display: 'flex', gap: 2, height: 10 }}>
          {shown.length === 0 ? (
            <Box style={{ flex: 1, borderRadius: 4, background: 'var(--mantine-color-gray-2)' }} />
          ) : (
            shown.map((p) => (
              <Tooltip key={p.method} label={describe(p)} withArrow>
                <Box style={{ flex: p.amount, minWidth: 4, borderRadius: 4, background: PAYMENT_COLORS[p.method] }} />
              </Tooltip>
            ))
          )}
        </Box>
        <Group gap="lg" aria-hidden>
          {payments.map((p) => (
            <Group key={p.method} gap={6} wrap="nowrap" align="baseline">
              <Box w={10} h={10} style={{ borderRadius: 2, background: PAYMENT_COLORS[p.method], alignSelf: 'center' }} />
              <Text size="sm">{PAYMENT_LABELS[p.method]}</Text>
              <Text size="sm" fw={600} style={num}>
                {formatMoney(p.amount, currency)}
              </Text>
              <Text size="xs" c="dimmed" style={num}>
                {share(p.amount)}% · {orders(p.transactions)}
              </Text>
            </Group>
          ))}
        </Group>
      </Stack>
    </Card>
  );
}
