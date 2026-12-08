import { Chip, Group, Stack, Text } from '@mantine/core';
import { useId } from 'react';
import type { PaymentMethod } from '../api/types';
import { PAYMENT_LABELS, PAYMENT_METHODS } from '../lib/payments';

interface PaymentMethodPickerProps {
  label?: string;
  description?: string;
  value: PaymentMethod | null;
  onChange: (method: PaymentMethod) => void;
  error?: string;
}

/** One-tap choice of how the customer paid. Nothing is preselected. */
export function PaymentMethodPicker({ label = 'Paid by', description, value, onChange, error }: PaymentMethodPickerProps) {
  const labelId = useId();
  return (
    <Stack gap={6}>
      <div>
        <Text size="sm" fw={500} id={labelId}>
          {label}
        </Text>
        {description && (
          <Text size="xs" c="dimmed">
            {description}
          </Text>
        )}
      </div>
      <Chip.Group multiple={false} value={value} onChange={(v) => onChange(v as PaymentMethod)}>
        <Group gap="xs" role="radiogroup" aria-labelledby={labelId}>
          {PAYMENT_METHODS.map((m) => (
            <Chip key={m} value={m} type="radio" variant="outline">
              {PAYMENT_LABELS[m]}
            </Chip>
          ))}
        </Group>
      </Chip.Group>
      {error && (
        <Text size="xs" c="var(--color-error-text)" role="alert">
          {error}
        </Text>
      )}
    </Stack>
  );
}
