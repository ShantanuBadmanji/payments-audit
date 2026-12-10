import { Card, Group, Text } from '@mantine/core';
import { IconArrowDownRight, IconArrowUpRight, IconMinus } from '@tabler/icons-react';

export interface Comparison {
  current: number;
  previous: number;
  /** Follows "vs", e.g. "previous 7 days". */
  period: string;
  /** Follows "None", e.g. "by this time yesterday"; defaults to "in the {period}". */
  within?: string;
}

/** A labelled headline number, optionally compared with an earlier period (higher is better). */
export function StatTile({ label, value, compare, note }: { label: string; value: string; compare?: Comparison; note?: string }) {
  return (
    <Card padding="md">
      <Text size="sm" c="dimmed">
        {label}
      </Text>
      {/* Proportional figures read better than tabular ones at this size. */}
      <Text fz={28} fw={600} lh={1.25} mt={4}>
        {value}
      </Text>
      {compare && <Change {...compare} />}
      {note && (
        <Text size="xs" c="dimmed" mt={4}>
          {note}
        </Text>
      )}
    </Card>
  );
}

function Change({ current, previous, period, within = `in the ${period}` }: Comparison) {
  if (previous === 0) {
    return (
      <Text size="xs" c="dimmed" mt={4}>
        {current === 0 ? `None ${within} either` : `None ${within}`}
      </Text>
    );
  }
  const pct = Math.round(((current - previous) / previous) * 100);
  const [Icon, color, word] =
    pct > 0
      ? [IconArrowUpRight, 'var(--color-success-text)', 'Up']
      : pct < 0
        ? [IconArrowDownRight, 'var(--color-error-text)', 'Down']
        : [IconMinus, 'var(--color-text-muted)', 'No change'];
  return (
    <Group gap={4} mt={4} wrap="nowrap">
      <Icon size={14} color={color} aria-hidden />
      <Text size="xs" c={color} fw={500}>
        {pct === 0 ? word : `${word} ${Math.abs(pct)}%`}
      </Text>
      <Text size="xs" c="dimmed">
        vs {period}
      </Text>
    </Group>
  );
}
