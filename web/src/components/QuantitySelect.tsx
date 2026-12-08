import { NumberInput, Select } from '@mantine/core';
import { useState } from 'react';

const MORE = 'more';
const QUICK = Array.from({ length: 10 }, (_, i) => i + 1);

interface QuantitySelectProps {
  value: number;
  onChange: (quantity: number) => void;
  /** Accessible name, e.g. "Quantity of Espresso". */
  label: string;
  /** Show the label above the field (in forms); otherwise it is only announced. */
  showLabel?: boolean;
  /** Largest quantity offered, e.g. what is left to deliver. */
  max?: number;
  /** Smallest quantity offered (an order that was paid can't shrink). */
  min?: number;
  /** Focus the field when it appears (e.g. first field in a dialog). */
  autoFocus?: boolean;
}

/**
 * Quick quantity picker, used at the counter, in order edits and for
 * deliveries: a dropdown of 1–10 (within min/max) covers most cases in one
 * tap; "More…" swaps in a number field when larger quantities are allowed.
 */
export function QuantitySelect({ value, onChange, label, showLabel, max = 10_000, min = 1, autoFocus }: QuantitySelectProps) {
  const [typing, setTyping] = useState(value > 10);
  const [text, setText] = useState<string | number>(value);
  const options = [
    ...QUICK.filter((n) => n >= min && n <= max).map((n) => ({ value: String(n), label: String(n) })),
    ...(max > 10 ? [{ value: MORE, label: 'More…' }] : []),
  ];
  const labelProps = showLabel ? { label } : { 'aria-label': label };

  if (typing) {
    return (
      <NumberInput
        {...labelProps}
        value={text}
        min={min}
        max={max}
        allowDecimal={false}
        allowNegative={false}
        clampBehavior="strict"
        autoFocus
        w={showLabel ? 220 : 96}
        onChange={(v) => {
          setText(v);
          if (typeof v === 'number' && v >= min && v <= max) onChange(v);
        }}
        // An empty or invalid field falls back to the last good quantity.
        onBlur={() => setText(value)}
      />
    );
  }
  return (
    <Select
      {...labelProps}
      data={options}
      value={String(value)}
      allowDeselect={false}
      w={showLabel ? 220 : 96}
      data-autofocus={autoFocus || undefined}
      comboboxProps={{ withinPortal: true }}
      onChange={(v) => {
        if (v === MORE) {
          setText(value);
          setTyping(true);
        } else if (v) {
          onChange(Number(v));
        }
      }}
    />
  );
}
