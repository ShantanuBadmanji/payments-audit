import { Chip, Group, Stack, Text, Textarea } from '@mantine/core';
import { useLocalStorage } from '@mantine/hooks';
import { useId, useState } from 'react';

const OTHER = '__other__';
const MAX_RECENT = 3;

/** The usual reasons an item can't be delivered. */
export const SHORT_REASONS = ['Out of stock', 'Customer left', 'Wrong item ordered', 'Damaged or spilled', 'Changed their mind'];

interface ReasonPickerProps {
  label: string;
  description?: string;
  /** Common reasons, offered as one-tap choices. */
  presets: string[];
  /** Remembers reasons typed under "Other" on this device and offers them next time. */
  storageKey?: string;
  onChange: (reason: string) => void;
  error?: string;
  maxLength?: number;
}

/**
 * One-tap choice of a common reason, with "Other" to type one. Reasons typed
 * here before (on this device) are offered too, so a shop's own wording
 * becomes a quick pick after first use. Call `remember` from
 * useRecentReasons once the reason is saved.
 */
export function ReasonPicker({ label, description, presets, storageKey, onChange, error, maxLength = 200 }: ReasonPickerProps) {
  const [recent] = useRecentReasons(storageKey);
  const choices = [...presets, ...recent.filter((r) => !presets.some((p) => p.toLowerCase() === r.toLowerCase()))];
  const [picked, setPicked] = useState<string | null>(null);
  const [typed, setTyped] = useState('');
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
      <Chip.Group
        multiple={false}
        value={picked}
        onChange={(v) => {
          setPicked(v);
          onChange(v === OTHER ? typed : v);
        }}
      >
        <Group gap="xs" role="radiogroup" aria-labelledby={labelId}>
          {choices.map((c) => (
            <Chip key={c} value={c} type="radio" size="sm" variant="outline">
              {c}
            </Chip>
          ))}
          <Chip value={OTHER} type="radio" size="sm" variant="outline">
            Other…
          </Chip>
        </Group>
      </Chip.Group>
      {picked === OTHER && (
        <Textarea
          aria-label={`${label} (your own words)`}
          placeholder="Type the reason"
          value={typed}
          onChange={(e) => {
            setTyped(e.currentTarget.value);
            onChange(e.currentTarget.value);
          }}
          maxLength={maxLength}
          autosize
          minRows={2}
          autoFocus
        />
      )}
      {error && (
        <Text size="xs" c="var(--color-error-text)" role="alert">
          {error}
        </Text>
      )}
    </Stack>
  );
}

/** Recently typed reasons for a picker, newest first, and a way to add one. */
export function useRecentReasons(storageKey: string | undefined): [string[], (reason: string) => void] {
  const [stored, setStored] = useLocalStorage<string[]>({
    key: storageKey ? `pams.reasons.${storageKey}` : 'pams.reasons.unused',
    defaultValue: [],
    getInitialValueInEffect: false,
  });
  const recent = storageKey && Array.isArray(stored) ? stored.filter((r) => typeof r === 'string') : [];
  const remember = (reason: string) => {
    const r = reason.trim();
    if (!storageKey || !r) return;
    setStored([r, ...recent.filter((x) => x.toLowerCase() !== r.toLowerCase())].slice(0, MAX_RECENT));
  };
  return [recent, remember];
}
