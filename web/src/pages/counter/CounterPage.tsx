import {
  ActionIcon,
  Alert,
  Badge,
  Button,
  Card,
  Center,
  Checkbox,
  Chip,
  Divider,
  Grid,
  Group,
  Kbd,
  Loader,
  ScrollArea,
  SimpleGrid,
  Stack,
  Text,
  TextInput,
  Title,
  UnstyledButton,
} from '@mantine/core';
import { useHotkeys } from '@mantine/hooks';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle, IconCash, IconQrcode, IconSearch, IconShoppingCartOff, IconX } from '@tabler/icons-react';
import { useEffect, useMemo, useState } from 'react';
import { isApiError } from '../../api/client';
import { useCredit } from '../../api/credit';
import { useItemList } from '../../api/items';
import { useCreateTransaction } from '../../api/transactions';
import type { CustomerRef, Item, PaymentMethod, Transaction } from '../../api/types';
import { useAuth } from '../../auth/useAuth';
import { CustomerSelect } from '../../components/CustomerSelect';
import { LoadError } from '../../components/LoadError';
import { QuantitySelect } from '../../components/QuantitySelect';
import { formatMoney } from '../../lib/money';
import { PAYMENT_LABELS } from '../../lib/payments';
import { matchesWords } from '../../lib/slug';
import { TransactionDrawer } from '../transactions/TransactionDrawer';
import classes from './CounterPage.module.css';
import { PendingPanel } from './PendingPanel';
import { ShortfallQueue } from './ShortfallQueue';

interface CartLine {
  item: Item;
  quantity: number;
}

const ALL = '__all__';

export default function CounterPage() {
  const { profile, can } = useAuth();
  const currency = profile?.org?.currency ?? 'USD';
  const [customer, setCustomer] = useState<CustomerRef | null>(null);
  const [cart, setCart] = useState<CartLine[]>([]);
  const [search, setSearch] = useState('');
  const [group, setGroup] = useState(ALL);
  const [error, setError] = useState<string | null>(null);
  const [opened, setOpened] = useState<Transaction | null>(null);
  const [useCreditOn, setUseCredit] = useState(true);
  // The method of the sale being recorded, to show which button is busy.
  const [paying, setPaying] = useState<PaymentMethod | 'CREDIT' | null>(null);
  const create = useCreateTransaction();
  // Credit from earlier undelivered items pays for this order first, unless
  // the cashier unticks it.
  const credit = useCredit(customer?.id, can('customers:read'));
  const balance = credit.data?.balance ?? 0;

  // The whole catalog is loaded once and filtered locally, so picking items
  // never waits on the network.
  const itemsQuery = useItemList({ search: '', group: '' });
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = itemsQuery;
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage();
  }, [hasNextPage, isFetchingNextPage, fetchNextPage]);
  const items = useMemo(() => itemsQuery.data?.pages.flatMap((p) => p.items) ?? [], [itemsQuery.data]);
  const groups = useMemo(() => [...new Set(items.map((i) => i.group))].sort(), [items]);
  const visible = useMemo(
    () =>
      items.filter(
        (i) => (group === ALL || i.group === group) && matchesWords(search, [i.slug, i.group, ...i.tags]),
      ),
    [items, group, search],
  );

  const total = cart.reduce((sum, l) => sum + l.item.price * l.quantity, 0);
  const creditUsed = useCreditOn ? Math.min(balance, total) : 0;
  const toPay = total - creditUsed;
  const inCart = (id: string) => cart.find((l) => l.item.id === id)?.quantity ?? 0;

  const add = (item: Item) => {
    setError(null);
    setCart((c) =>
      c.some((l) => l.item.id === item.id)
        ? c.map((l) => (l.item.id === item.id ? { ...l, quantity: l.quantity + 1 } : l))
        : [...c, { item, quantity: 1 }],
    );
  };
  const setQuantity = (id: string, quantity: number) =>
    setCart((c) => c.map((l) => (l.item.id === id ? { ...l, quantity } : l)));
  const remove = (id: string) => setCart((c) => c.filter((l) => l.item.id !== id));
  const reset = () => {
    setCart([]);
    setCustomer(null);
    setUseCredit(true);
    setSearch('');
    setError(null);
  };

  const canComplete = customer !== null && cart.length > 0 && !create.isPending;
  // One tap records the sale and how it was paid. With nothing to pay
  // (credit covers it all) no method is needed.
  const complete = (method: PaymentMethod) => {
    if (!canComplete) return;
    setError(null);
    setPaying(toPay > 0 ? method : 'CREDIT');
    create.mutate(
      {
        customerId: customer.id,
        lines: cart.map((l) => ({ itemId: l.item.id, quantity: l.quantity })),
        ...(creditUsed > 0 && { creditAmount: creditUsed }),
        ...(toPay > 0 && { paymentMethod: method }),
      },
      {
        onSuccess: (t) => {
          const paid = t.total - t.creditApplied;
          const byMethod = t.paymentMethod ? ` by ${PAYMENT_LABELS[t.paymentMethod]}` : '';
          notifications.show({
            color: 'teal',
            title: 'Sale recorded',
            message:
              paid === 0
                ? `${formatMoney(t.total, t.currency)} for ${t.customer.displayName}, paid with credit`
                : t.creditApplied > 0
                  ? `${formatMoney(paid, t.currency)}${byMethod} for ${t.customer.displayName} (${formatMoney(t.creditApplied, t.currency)} paid with credit)`
                  : `${formatMoney(t.total, t.currency)}${byMethod} for ${t.customer.displayName}`,
          });
          reset();
        },
        onError: (err) => {
          // Name the cart line behind a "lines[i].itemId" error (an item
          // deleted since the catalog was loaded).
          const missing = isApiError(err)
            ? Object.keys(err.fields)
                .map((k) => /^lines\[(\d+)\]\.itemId$/.exec(k))
                .flatMap((m) => (m ? [cart[Number(m[1])]?.item.name] : []))
                .filter(Boolean)
            : [];
          if (missing.length > 0) {
            setError(`No longer available: ${missing.join(', ')}. Remove it and try again.`);
            void itemsQuery.refetch();
          } else if (isApiError(err) && err.fields.creditAmount) {
            // The balance changed since it was loaded.
            setError("The customer's credit changed. Check the amount and try again.");
            void credit.refetch();
          } else {
            setError(isApiError(err) ? err.message : 'Could not record the sale. Please try again.');
          }
        },
        onSettled: () => setPaying(null),
      },
    );
  };
  // An empty ignore-list lets the shortcuts fire while typing in a field;
  // they stay off while an order's details are open on top of the screen.
  useHotkeys(
    [
      ['mod+Enter', () => opened === null && complete('CASH')],
      ['mod+shift+Enter', () => opened === null && complete('UPI')],
    ],
    [],
  );

  return (
    <Grid gap="lg">
      <Grid.Col span={{ base: 12, md: 7, lg: 8 }}>
        <Stack>
          <Title order={1} size="h2">
            Billing
          </Title>
          <CustomerSelect value={customer} onChange={setCustomer} canCreate={can('customers:create')} autoFocus />
          <TextInput
            aria-label="Search items"
            placeholder="Search items (Enter adds the first match)"
            leftSection={<IconSearch size={16} />}
            value={search}
            onChange={(e) => setSearch(e.currentTarget.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && visible.length > 0 && search.trim()) {
                e.preventDefault();
                add(visible[0]);
                setSearch('');
              } else if (e.key === 'Escape') {
                setSearch('');
              }
            }}
          />
          {groups.length > 1 && (
            <Chip.Group multiple={false} value={group} onChange={setGroup}>
              <Group gap="xs" role="group" aria-label="Item groups">
                <Chip value={ALL} size="sm">
                  All
                </Chip>
                {groups.map((g) => (
                  <Chip key={g} value={g} size="sm">
                    {g}
                  </Chip>
                ))}
              </Group>
            </Chip.Group>
          )}

          {itemsQuery.isError ? (
            <LoadError what="items" onRetry={() => void itemsQuery.refetch()} />
          ) : itemsQuery.isPending ? (
            <Center py="xl">
              <Loader aria-label="Loading items" />
            </Center>
          ) : visible.length === 0 ? (
            <Text c="dimmed">{items.length === 0 ? 'No items yet. Add some on the Items page.' : 'No items match.'}</Text>
          ) : (
            <SimpleGrid cols={{ base: 2, xs: 3, lg: 4 }} spacing="sm">
              {visible.map((it) => (
                <UnstyledButton key={it.id} className={classes.item} onClick={() => add(it)} aria-label={`Add ${it.name}`}>
                  <Group justify="space-between" align="flex-start" wrap="nowrap" gap={4}>
                    <Text fw={600} size="sm" lineClamp={2}>
                      {it.name}
                    </Text>
                    {inCart(it.id) > 0 && (
                      <Badge size="sm" circle aria-label={`${inCart(it.id)} in order`}>
                        {inCart(it.id)}
                      </Badge>
                    )}
                  </Group>
                  <Text size="sm" c="dimmed">
                    {formatMoney(it.price, currency)}
                  </Text>
                </UnstyledButton>
              ))}
            </SimpleGrid>
          )}
        </Stack>
      </Grid.Col>

      <Grid.Col span={{ base: 12, md: 5, lg: 4 }}>
        <div className={classes.rail}>
          <Card className={classes.cart} padding="md" component="section" aria-label="Current order">
            <Stack gap="sm">
              <Group justify="space-between">
                <Title order={2} size="h4">
                  Order
                </Title>
                {cart.length > 0 && (
                  <Button variant="subtle" size="compact-sm" color="pamsSlate" onClick={() => setCart([])}>
                    Clear
                  </Button>
                )}
              </Group>
              {cart.length === 0 ? (
                <Stack align="center" gap={4} py="lg">
                  <IconShoppingCartOff size={28} aria-hidden color="var(--color-text-muted)" />
                  <Text c="dimmed" size="sm">
                    Tap items to add them.
                  </Text>
                </Stack>
              ) : (
                <ScrollArea.Autosize
                  mah="min(420px, 34vh)"
                  type="auto"
                  // Vertical only: long item names truncate instead of
                  // widening the rows (Autosize sizes its content to min-content).
                  scrollbars="y"
                  styles={{ content: { minWidth: 0 } }}
                >
                  <Stack gap="xs">
                    {cart.map((l) => (
                      // On a narrow card the name takes its own row and
                      // the controls wrap below it, rather than squeezing it.
                      <Group key={l.item.id} wrap="wrap" gap="xs" align="center" style={{ rowGap: 4 }}>
                        <Stack gap={0} style={{ flex: '1 1 96px', minWidth: 0 }}>
                          <Text size="sm" fw={500} truncate>
                            {l.item.name}
                          </Text>
                          <Text size="xs" c="dimmed">
                            {formatMoney(l.item.price, currency)} each
                          </Text>
                        </Stack>
                        <Group wrap="nowrap" gap="xs" ml="auto">
                          <QuantitySelect
                            label={`Quantity of ${l.item.name}`}
                            value={l.quantity}
                            onChange={(q) => setQuantity(l.item.id, q)}
                          />
                          <Text size="sm" miw={56} ta="right" style={{ fontVariantNumeric: 'tabular-nums' }}>
                            {formatMoney(l.item.price * l.quantity, currency)}
                          </Text>
                          <ActionIcon
                            variant="subtle"
                            color="pamsSlate"
                            aria-label={`Remove ${l.item.name}`}
                            onClick={() => remove(l.item.id)}
                          >
                            <IconX size={16} />
                          </ActionIcon>
                        </Group>
                      </Group>
                    ))}
                  </Stack>
                </ScrollArea.Autosize>
              )}
              <Divider />
              {balance > 0 && cart.length > 0 && (
                <Checkbox
                  checked={useCreditOn}
                  onChange={(e) => setUseCredit(e.currentTarget.checked)}
                  label={`Use ${customer?.displayName}'s credit`}
                  description={`${formatMoney(balance, currency)} available`}
                />
              )}
              {creditUsed > 0 && (
                <>
                  <Group justify="space-between">
                    <Text size="sm">Subtotal</Text>
                    <Text size="sm" style={{ fontVariantNumeric: 'tabular-nums' }}>
                      {formatMoney(total, currency)}
                    </Text>
                  </Group>
                  <Group justify="space-between">
                    <Text size="sm">Credit used</Text>
                    <Text size="sm" style={{ fontVariantNumeric: 'tabular-nums' }}>
                      −{formatMoney(creditUsed, currency)}
                    </Text>
                  </Group>
                </>
              )}
              <Group justify="space-between">
                <Text fw={600}>{creditUsed > 0 ? 'To pay' : 'Total'}</Text>
                <Text fw={700} size="xl" style={{ fontVariantNumeric: 'tabular-nums' }} aria-live="polite">
                  {formatMoney(toPay, currency)}
                </Text>
              </Group>
              {error && (
                <Alert color="red" icon={<IconAlertCircle size={18} />} role="alert" p="xs">
                  {error}
                </Alert>
              )}
              {cart.length > 0 && toPay === 0 ? (
                <Button size="lg" fullWidth disabled={!canComplete} loading={paying === 'CREDIT'} onClick={() => complete('CASH')}>
                  {creditUsed > 0 ? 'Complete, paid with credit' : 'Complete (nothing to pay)'}
                </Button>
              ) : (
                <Stack gap={6}>
                  <Text size="sm" fw={500} ta="center">
                    Complete the sale: paid by
                  </Text>
                  <SimpleGrid cols={2} spacing="xs">
                    <Button
                      size="lg"
                      leftSection={<IconCash size={20} aria-hidden />}
                      disabled={!canComplete}
                      loading={paying === 'CASH'}
                      onClick={() => complete('CASH')}
                      aria-label="Cash: complete the sale"
                    >
                      Cash
                    </Button>
                    <Button
                      size="lg"
                      leftSection={<IconQrcode size={20} aria-hidden />}
                      disabled={!canComplete}
                      loading={paying === 'UPI'}
                      onClick={() => complete('UPI')}
                      aria-label="UPI: complete the sale"
                    >
                      UPI
                    </Button>
                  </SimpleGrid>
                </Stack>
              )}
              <Text size="xs" c="dimmed" ta="center">
                {customer === null ? (
                  'Choose a customer to complete the sale.'
                ) : toPay === 0 && cart.length > 0 ? (
                  <>
                    Shortcut: <Kbd size="xs">Ctrl</Kbd>/<Kbd size="xs">⌘</Kbd> + <Kbd size="xs">Enter</Kbd>
                  </>
                ) : (
                  <>
                    Cash: <Kbd size="xs">Ctrl</Kbd>/<Kbd size="xs">⌘</Kbd> + <Kbd size="xs">Enter</Kbd> · UPI: add{' '}
                    <Kbd size="xs">Shift</Kbd>
                  </>
                )}
              </Text>
            </Stack>
          </Card>
          {can('transactions:settle') && <ShortfallQueue />}
          {can('transactions:fulfill') && <PendingPanel onOpen={setOpened} />}
        </div>
      </Grid.Col>
      <TransactionDrawer id={opened?.id ?? null} initial={opened ?? undefined} onClose={() => setOpened(null)} />
    </Grid>
  );
}
