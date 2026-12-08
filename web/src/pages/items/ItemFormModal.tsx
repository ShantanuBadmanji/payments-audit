import { Alert, Autocomplete, Button, Group, Modal, SimpleGrid, Stack, TagsInput, TextInput } from '@mantine/core';
import { useForm } from '@mantine/form';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle } from '@tabler/icons-react';
import { useState } from 'react';
import { useItemFacets, useSaveItem, type ItemInput } from '../../api/items';
import type { Item } from '../../api/types';
import { applyServerErrors } from '../../lib/forms';
import { currencySymbol, fromMinor, minorUnits, toMinor } from '../../lib/money';
import { kebab, normalizeTags } from '../../lib/slug';

interface Values {
  name: string;
  price: string;
  group: string;
  tags: string[];
}

const FIELDS = ['name', 'price', 'group', 'tags'];
/** Mirrors the server's MaxPrice (minor units). */
const MAX_PRICE = 100_000_000_000;

/** Shows what a free-text group or tag will be stored as, when that differs. */
function savedAs(v: string): string | null {
  const k = kebab(v);
  return k && k !== v.trim() ? `Saved as “${k}”` : null;
}

/** Add (item = null) or edit an item. Mount it only while open. */
export function ItemFormModal({ item, currency, onClose }: { item: Item | null; currency: string; onClose: () => void }) {
  const save = useSaveItem();
  const facets = useItemFacets();
  const [formError, setFormError] = useState<string | null>(null);
  const digits = minorUnits(currency);
  const example = digits > 0 ? `3.${'5'.padEnd(digits, '0')}` : '350';

  const form = useForm<Values>({
    initialValues: {
      name: item?.name ?? '',
      price: item ? fromMinor(item.price, currency) : '',
      group: item?.group ?? '',
      tags: item?.tags ?? [],
    },
    validate: {
      name: (v) => (!v.trim() ? 'Enter a name' : !kebab(v) ? 'Use at least one letter or digit' : null),
      price: (v) => {
        const minor = toMinor(v, currency);
        if (minor === null) {
          return digits > 0
            ? `Enter a price like ${example} (up to ${digits} decimal places)`
            : `Enter a whole number like ${example}`;
        }
        return minor > MAX_PRICE ? 'That price is too large' : null;
      },
      group: (v) => (kebab(v) ? null : 'Enter a group, e.g. coffee'),
    },
  });

  const submit = (v: Values) => {
    setFormError(null);
    const input: ItemInput = {
      name: v.name.trim(),
      price: toMinor(v.price, currency) ?? 0,
      group: kebab(v.group),
      tags: normalizeTags(v.tags),
    };
    save.mutate(
      { id: item?.id, input },
      {
        onSuccess: (saved) => {
          notifications.show({ color: 'teal', message: `${item ? 'Saved' : 'Added'} ${saved.name}` });
          onClose();
        },
        onError: (err) => setFormError(applyServerErrors(form, err, FIELDS)),
      },
    );
  };

  const values = form.getValues();
  return (
    <Modal opened onClose={onClose} title={item ? `Edit ${item.name}` : 'Add item'} size="lg">
      <form noValidate onSubmit={form.onSubmit(submit)}>
        <Stack>
          {formError && (
            <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert">
              {formError}
            </Alert>
          )}
          <TextInput label="Name" required data-autofocus {...form.getInputProps('name')} />
          <SimpleGrid cols={{ base: 1, xs: 2 }}>
            <TextInput
              label="Price"
              description={`In ${currency}`}
              required
              inputMode={digits > 0 ? 'decimal' : 'numeric'}
              placeholder={example}
              leftSection={currencySymbol(currency)}
              {...form.getInputProps('price')}
            />
            <Autocomplete
              label="Group"
              description={savedAs(values.group) ?? 'Used to group reports, e.g. coffee'}
              required
              data={facets.data?.groups.map((g) => g.name) ?? []}
              {...form.getInputProps('group')}
            />
          </SimpleGrid>
          <TagsInput
            label="Tags"
            description="Optional, e.g. hot, breakfast. Press Enter or comma after each tag."
            data={facets.data?.tags.map((t) => t.name) ?? []}
            maxTags={20}
            clearable
            {...form.getInputProps('tags')}
          />
          <Group justify="flex-end" mt="sm">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={save.isPending}>
              {item ? 'Save changes' : 'Add item'}
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}
