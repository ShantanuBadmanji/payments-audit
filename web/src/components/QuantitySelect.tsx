import { NumberInput, Select } from '@mantine/core';
import { useState } from 'react';

const MORE = 'more';
const QUICK = Array.from({ length: 10 }, (_, i) => String(i + 1));
const OPTIONS = [...QUICK.map((v) => ({ value: v, label: v })), { value: MORE, label: 'More…' }];

interface QuantitySelectProps {
  value: number;
  onChange: (quantity: number) => void;
  /** Accessible name, e.g. "Quantity of Espresso". */
  label: string;
  max?: number;
}

/**
 * Quantity picker for the counter: a 1–10 dropdown covers most orders in one
 * tap; "More…" swaps in a number field for larger quantities.
 */
export function QuantitySelect({ value, onChange, label, max = 10_000 }: QuantitySelectProps) {
  const [typing, setTyping] = useState(value > 10);
  const [text, setText] = useState<string | number>(value);

  if (typing) {
    return (
      <NumberInput
        aria-label={label}
        value={text}
        min={1}
        max={max}
        allowDecimal={false}
        allowNegative={false}
        clampBehavior="strict"
        autoFocus
        w={96}
        onChange={(v) => {
          setText(v);
          if (typeof v === 'number' && v >= 1) onChange(v);
        }}
        // An empty or invalid field falls back to the last good quantity.
        onBlur={() => setText(value)}
      />
    );
  }
  return (
    <Select
      aria-label={label}
      data={OPTIONS}
      value={String(value)}
      allowDeselect={false}
      w={96}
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
