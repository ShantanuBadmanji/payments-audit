import {
  Alert,
  Button,
  Group,
  Modal,
  Stack,
  TagsInput,
  Text,
  TextInput,
} from "@mantine/core";
import { useForm } from "@mantine/form";
import { notifications } from "@mantine/notifications";
import { IconAlertCircle } from "@tabler/icons-react";
import { useState } from "react";
import { isApiError } from "../../api/client";
import { useSaveCustomer, type CustomerInput } from "../../api/customers";
import type { Customer, CustomerRef } from "../../api/types";
import { applyServerErrors } from "../../lib/forms";
import { kebab, normalizeTags } from "../../lib/slug";
import { CustomerPicker } from "./CustomerPicker";

interface Values {
  displayName: string;
  slug: string;
  tags: string[];
  associations: CustomerRef[];
}

const FIELDS = ["displayName", "slug", "tags", "associations"];
const MAX_NAME = 100;

/** Add (customer = null) or edit a customer. Mount it only while open. */
export function CustomerFormModal({
  customer,
  onClose,
  initialName,
  onSaved,
}: {
  customer: Customer | null;
  onClose: () => void;
  /** Prefills the name when adding (e.g. from the customer search box). */
  initialName?: string;
  /** Called with the saved customer, before onClose. */
  onSaved?: (saved: Customer) => void;
}) {
  const save = useSaveCustomer();
  const [formError, setFormError] = useState<string | null>(null);
  const [suggestion, setSuggestion] = useState<string | null>(null);
  // The slug follows the name until the user types their own (an existing
  // customer whose slug was already customized starts unlinked).
  const [slugLinked, setSlugLinked] = useState(
    !customer || customer.slug === kebab(customer.displayName),
  );

  const form = useForm<Values>({
    initialValues: {
      displayName: customer?.displayName ?? initialName ?? "",
      slug: customer?.slug ?? (initialName ? kebab(initialName) : ""),
      tags: customer?.tags ?? [],
      associations: customer?.associations ?? [],
    },
    validate: {
      displayName: (v, all) =>
        !v.trim()
          ? "Enter a name"
          : v.trim().length > MAX_NAME
            ? `Use at most ${MAX_NAME} characters`
            : !kebab(v) && !kebab(all.slug)
              ? "Use at least one letter or digit"
              : null,
      slug: (v) => (v.trim() && !kebab(v) ? "Use letters or digits" : null),
    },
  });

  const nameInput = form.getInputProps("displayName");
  const slugInput = form.getInputProps("slug");

  const submit = (v: Values) => {
    setFormError(null);
    setSuggestion(null);
    const input: CustomerInput = {
      displayName: v.displayName.trim(),
      slug: kebab(v.slug) || undefined,
      tags: normalizeTags(v.tags),
      associationIds: v.associations.map((a) => a.id),
    };
    save.mutate(
      { id: customer?.id, input },
      {
        onSuccess: (saved) => {
          notifications.show({
            color: "teal",
            message: `${customer ? "Saved" : "Added"} ${saved.displayName}`,
          });
          onSaved?.(saved);
          onClose();
        },
        onError: (err) => {
          setFormError(
            applyServerErrors(form, err, FIELDS, {
              associationIds: "associations",
            }),
          );
          if (
            isApiError(err, 409) &&
            typeof err.details.suggestion === "string"
          )
            setSuggestion(err.details.suggestion);
        },
      },
    );
  };

  return (
    <Modal
      opened
      onClose={onClose}
      title={customer ? `Edit ${customer.displayName}` : "Add customer"}
      size="lg"
    >
      <form noValidate onSubmit={form.onSubmit(submit)}>
        <Stack>
          {formError && (
            <Alert
              color="red"
              icon={<IconAlertCircle size={18} />}
              role="alert"
            >
              {formError}
            </Alert>
          )}
          <TextInput
            label="Name"
            required
            data-autofocus
            {...nameInput}
            onChange={(e) => {
              nameInput.onChange(e);
              if (slugLinked)
                form.setFieldValue("slug", kebab(e.currentTarget.value));
            }}
          />
          <Stack gap={6}>
            <TextInput
              label="Slug"
              description="Lowercase words joined by hyphens, used to find the customer. Fills in from the name."
              {...slugInput}
              onChange={(e) => {
                slugInput.onChange(e);
                setSlugLinked(e.currentTarget.value === "");
                setSuggestion(null);
              }}
              onBlur={(e) => {
                slugInput.onBlur?.(e);
                const k = kebab(form.getValues().slug);
                if (k) form.setFieldValue("slug", k);
              }}
            />
            {suggestion && (
              <Group gap="xs">
                <Text size="sm">Available:</Text>
                <Button
                  variant="light"
                  size="compact-sm"
                  onClick={() => {
                    form.setFieldValue("slug", suggestion);
                    form.clearFieldError("slug");
                    setSlugLinked(false);
                    setSuggestion(null);
                  }}
                >
                  Use {suggestion}
                </Button>
              </Group>
            )}
          </Stack>
          <CustomerPicker
            label="Associated with"
            description="Family members or references. Search then shows this customer as “assoc of …”."
            value={form.getValues().associations}
            onChange={(refs) => form.setFieldValue("associations", refs)}
            excludeId={customer?.id}
            error={form.errors.associations}
          />
          <TagsInput
            label="Tags"
            description="Optional, e.g. vip. Press Enter or comma after each tag."
            maxTags={20}
            clearable
            {...form.getInputProps("tags")}
          />
          <Group justify="flex-end" mt="sm">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={save.isPending}>
              {customer ? "Save changes" : "Add customer"}
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}
