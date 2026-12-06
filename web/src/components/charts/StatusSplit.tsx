import { Box, Group, Stack, Text } from '@mantine/core';
import type { Amounts } from '../../api/reports';
import { formatMoney } from '../../lib/money';

// Status colors are reserved for status and always appear with their label.
const PARTS = [
  { key: 'fulfilled', label: 'Fulfilled', color: '#0aac23' },
  { key: 'pending', label: 'Pending', color: '#fbb315' },
  { key: 'failed', label: 'Failed', color: '#dc3c3d' },
] as const;

/** How the total splits by fulfillment status: a thin bar, with the figures beside it. */
export function StatusSplit({ amounts, currency }: { amounts: Amounts; currency: string }) {
  const whole = amounts.fulfilled + amounts.pending + amounts.failed;
  const share = (v: number) => (whole > 0 ? Math.round((v / whole) * 100) : 0);
  const description = PARTS.map((p) => `${p.label} ${formatMoney(amounts[p.key], currency)} (${share(amounts[p.key])}%)`).join(', ');
  return (
    <Stack gap="xs">
      <Box role="img" aria-label={`By status: ${description}`} style={{ display: 'flex', gap: 2, height: 8 }}>
        {whole === 0 ? (
          <Box style={{ flex: 1, borderRadius: 4, background: 'var(--mantine-color-gray-2)' }} />
        ) : (
          PARTS.filter((p) => amounts[p.key] > 0).map((p) => (
            <Box key={p.key} style={{ flex: amounts[p.key], borderRadius: 4, background: p.color }} />
          ))
        )}
      </Box>
      <Group gap="lg" aria-hidden>
        {PARTS.map((p) => (
          <Group key={p.key} gap={6} wrap="nowrap">
            <Box w={10} h={10} style={{ borderRadius: 2, background: p.color }} />
            <Text size="sm">{p.label}</Text>
            <Text size="sm" fw={600}>
              {formatMoney(amounts[p.key], currency)}
            </Text>
            <Text size="xs" c="dimmed">
              {share(amounts[p.key])}%
            </Text>
          </Group>
        ))}
      </Group>
    </Stack>
  );
}
