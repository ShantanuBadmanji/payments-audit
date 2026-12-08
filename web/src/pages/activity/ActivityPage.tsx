import { ActionIcon, Anchor, Button, Center, Group, Loader, Select, Stack, Table, Text, VisuallyHidden } from '@mantine/core';
import { DatePickerInput, type DatesRangeValue } from '@mantine/dates';
import { IconChevronDown, IconChevronRight } from '@tabler/icons-react';
import { Fragment, useState } from 'react';
import { useActivity, useUsers, type ActivityFilter } from '../../api/admin';
import type { AuditEntity, AuditEntry } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { LoadError } from '../../components/LoadError';
import { PageHeader } from '../../components/PageHeader';
import { ToneBadge, type Tone } from '../../components/StatusBadge';
import { ACTION_LABELS, ENTITY_LABELS, ENTITY_OPTIONS, fieldLabel, formatChangeValue } from '../../lib/audit';
import { addDays, formatDateTime, todayIn } from '../../lib/dates';
import { TransactionDrawer } from '../transactions/TransactionDrawer';

const ACTION_TONES: Partial<Record<string, Tone>> = {
  create: 'positive',
  enable: 'positive',
  reactivate: 'positive',
  delete: 'negative',
  deprecate: 'negative',
  disable: 'negative',
  suspend: 'negative',
  'transfer-ownership': 'warning',
  'password-reset': 'warning',
  'short-request': 'warning',
  'short-approve': 'warning',
  'short-reject': 'neutral',
  'credit-adjust': 'warning',
};

export default function ActivityPage() {
  const { can, profile } = useAuth();
  const tz = profile?.org?.timezone ?? 'UTC';
  const currency = profile?.org?.currency ?? 'USD';
  const today = todayIn(tz);
  const [entity, setEntity] = useState<string | null>(null);
  const [actorId, setActorId] = useState<string | null>(null);
  const [range, setRange] = useState<DatesRangeValue<string>>([null, null]);
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [txnId, setTxnId] = useState<string | null>(null);
  const users = useUsers(can('users:read'));

  const filter: ActivityFilter = {
    entity: (entity ?? '') as ActivityFilter['entity'],
    actorId: actorId ?? '',
    action: '',
    start: range[0] ?? '',
    end: range[1] ?? range[0] ?? '',
  };
  const activity = useActivity(filter);
  const rows = activity.data?.pages.flatMap((p) => p.items) ?? [];
  const filtered = Boolean(entity || actorId || range[0]);
  const toggle = (id: string) =>
    setOpen((s) => {
      const next = new Set(s);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  return (
    <Stack>
      <PageHeader title="Activity log" />
      <Text c="dimmed" size="sm" maw={720}>
        Every change to records, users, roles and settings, newest first. Routine fulfillment steps are recorded on the
        transaction itself rather than here.
      </Text>
      <Group gap="sm" align="flex-end">
        <Select
          label="Record type"
          placeholder="All records"
          data={ENTITY_OPTIONS}
          value={entity}
          onChange={setEntity}
          clearable
          w={{ base: '100%', xs: 200 }}
        />
        {can('users:read') && (
          <Select
            label="Who"
            placeholder="Anyone"
            data={(users.data?.items ?? []).map((u) => ({ value: u.id, label: u.displayName }))}
            value={actorId}
            onChange={setActorId}
            searchable
            clearable
            w={{ base: '100%', xs: 220 }}
          />
        )}
        <DatePickerInput
          type="range"
          label="Dates"
          placeholder="Any date"
          value={range}
          onChange={setRange}
          allowSingleDateInRange
          clearable
          maxDate={today}
          valueFormat="D MMM YYYY"
          presets={[
            { value: [today, today], label: 'Today' },
            { value: [addDays(today, -6), today], label: 'Last 7 days' },
            { value: [addDays(today, -29), today], label: 'Last 30 days' },
          ]}
          w={{ base: '100%', xs: 260 }}
        />
      </Group>

      {activity.isError ? (
        <LoadError what="the activity log" onRetry={() => void activity.refetch()} />
      ) : activity.isPending ? (
        <Center py="xl">
          <Loader aria-label="Loading activity" />
        </Center>
      ) : rows.length === 0 ? (
        <Text c="dimmed" py="lg">
          {filtered ? 'No activity matches these filters.' : 'No activity yet.'}
        </Text>
      ) : (
        <Table.ScrollContainer minWidth={720}>
          <Table
            verticalSpacing="sm"
            bg="var(--mantine-color-white)"
            style={{ opacity: activity.isPlaceholderData ? 0.55 : 1, transition: 'opacity 120ms' }}
            aria-busy={activity.isFetching}
          >
            <Table.Thead>
              <Table.Tr>
                <Table.Th w={44}>
                  <VisuallyHidden>Details</VisuallyHidden>
                </Table.Th>
                <Table.Th>When</Table.Th>
                <Table.Th>Who</Table.Th>
                <Table.Th>Action</Table.Th>
                <Table.Th>Record</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((e) => {
                const expanded = open.has(e.id);
                const label = `changes in ${ENTITY_LABELS[e.entity]?.toLowerCase() ?? e.entity} entry from ${formatDateTime(e.at, tz)}`;
                return (
                  <Fragment key={e.id}>
                    <Table.Tr>
                      <Table.Td>
                        {e.changes.length > 0 && (
                          <ActionIcon
                            variant="subtle"
                            aria-expanded={expanded}
                            aria-controls={`changes-${e.id}`}
                            aria-label={`${expanded ? 'Hide' : 'Show'} ${label}`}
                            onClick={() => toggle(e.id)}
                          >
                            {expanded ? <IconChevronDown size={18} /> : <IconChevronRight size={18} />}
                          </ActionIcon>
                        )}
                      </Table.Td>
                      <Table.Td style={{ whiteSpace: 'nowrap' }}>
                        <Text size="sm">{formatDateTime(e.at, tz)}</Text>
                      </Table.Td>
                      <Table.Td>
                        <Text size="sm">{e.actorName || 'Unknown'}</Text>
                      </Table.Td>
                      <Table.Td>
                        <ToneBadge tone={ACTION_TONES[e.action] ?? 'neutral'}>{ACTION_LABELS[e.action] ?? e.action}</ToneBadge>
                      </Table.Td>
                      <Table.Td>
                        <Text size="xs" c="dimmed">
                          {ENTITY_LABELS[e.entity as AuditEntity] ?? e.entity}
                        </Text>
                        {e.entity === 'transaction' && can('transactions:read') ? (
                          <Anchor component="button" type="button" size="sm" ta="left" onClick={() => setTxnId(e.entityId)}>
                            {e.summary}
                          </Anchor>
                        ) : (
                          <Text size="sm">{e.summary}</Text>
                        )}
                      </Table.Td>
                    </Table.Tr>
                    {expanded && (
                      <Table.Tr id={`changes-${e.id}`}>
                        <Table.Td />
                        <Table.Td colSpan={4} pt={0}>
                          <Changes entry={e} currency={currency} tz={tz} />
                        </Table.Td>
                      </Table.Tr>
                    )}
                  </Fragment>
                );
              })}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}

      {activity.hasNextPage && (
        <Button variant="default" onClick={() => void activity.fetchNextPage()} loading={activity.isFetchingNextPage} mx="auto">
          Load more
        </Button>
      )}
      {txnId && <TransactionDrawer id={txnId} onClose={() => setTxnId(null)} />}
    </Stack>
  );
}

function Changes({ entry, currency, tz }: { entry: AuditEntry; currency: string; tz: string }) {
  const single = entry.action === 'create' || entry.action === 'delete';
  const fmt = (field: string, v: unknown) => formatChangeValue(field, v, currency, tz);
  return (
    <Table withTableBorder verticalSpacing={4} fz="sm" bg="var(--mantine-color-gray-0)">
      <Table.Thead>
        <Table.Tr>
          <Table.Th w="25%">Field</Table.Th>
          {single ? (
            <Table.Th>{entry.action === 'create' ? 'Value' : 'Last value'}</Table.Th>
          ) : (
            <>
              <Table.Th>Before</Table.Th>
              <Table.Th>After</Table.Th>
            </>
          )}
        </Table.Tr>
      </Table.Thead>
      <Table.Tbody>
        {entry.changes.map((c) => (
          <Table.Tr key={c.field}>
            <Table.Td>{fieldLabel(c.field)}</Table.Td>
            {single ? (
              <Table.Td>{fmt(c.field, entry.action === 'create' ? c.after : c.before)}</Table.Td>
            ) : (
              <>
                <Table.Td c="dimmed">{fmt(c.field, c.before)}</Table.Td>
                <Table.Td>{fmt(c.field, c.after)}</Table.Td>
              </>
            )}
          </Table.Tr>
        ))}
      </Table.Tbody>
    </Table>
  );
}
