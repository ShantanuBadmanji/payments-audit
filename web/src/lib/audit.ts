import type { AuditAction, AuditEntity } from '../api/types';
import { formatMoney } from './money';
import { PAYMENT_LABELS, type PaymentSource } from './payments';

export const ACTION_LABELS: Record<AuditAction, string> = {
  create: 'Created',
  update: 'Edited',
  delete: 'Deleted',
  deprecate: 'Deprecated',
  disable: 'Disabled',
  enable: 'Enabled',
  'password-reset': 'Password reset',
  'password-change': 'Password changed',
  'transfer-ownership': 'Ownership transferred',
  suspend: 'Suspended',
  reactivate: 'Reactivated',
  'short-request': 'Short requested',
  'short-approve': 'Closed as short',
  'short-reject': 'Short rejected',
  'credit-adjust': 'Credit adjusted',
};

export const ENTITY_LABELS: Record<AuditEntity, string> = {
  transaction: 'Transaction',
  customer: 'Customer',
  item: 'Item',
  user: 'User',
  role: 'Role',
  org: 'Organization',
};

export const ENTITY_OPTIONS = (Object.keys(ENTITY_LABELS) as AuditEntity[]).map((value) => ({
  value,
  label: ENTITY_LABELS[value],
}));

const FIELD_LABELS: Record<string, string> = {
  displayName: 'Name',
  lineItems: 'Items',
  fulfillmentStatus: 'Status',
  deprecatedReason: 'Reason',
  roleIds: 'Roles',
  creditApplied: 'Credit applied',
  creditBalance: 'Credit balance',
  deliveredQty: 'Delivered',
  shortQty: 'Closed as short',
  paymentMethod: 'Paid by',
  creditShare: 'Paid with credit',
};

/** "displayName" → "Name", "deprecatedAt" → "Deprecated at". */
export function fieldLabel(field: string): string {
  if (FIELD_LABELS[field]) return FIELD_LABELS[field];
  const words = field.replace(/([a-z])([A-Z])/g, '$1 $2').toLowerCase();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

const MONEY_FIELDS = new Set(['price', 'total', 'creditApplied', 'creditBalance', 'creditShare']);
const ISO_TIME = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z$/;

/** A changed value as text; amounts in minor units are shown as money. */
export function formatChangeValue(field: string, v: unknown, currency: string, timeZone: string): string {
  if (v === null || v === undefined || v === '') return '—';
  if (typeof v === 'boolean') return v ? 'Yes' : 'No';
  if (typeof v === 'number') return MONEY_FIELDS.has(field) ? formatMoney(v, currency) : String(v);
  if (typeof v === 'string') {
    if (field === 'paymentMethod' && v in PAYMENT_LABELS) return PAYMENT_LABELS[v as PaymentSource];
    if (ISO_TIME.test(v)) {
      return new Intl.DateTimeFormat(undefined, { timeZone, dateStyle: 'medium', timeStyle: 'short' }).format(new Date(v));
    }
    return v;
  }
  if (Array.isArray(v)) return v.length === 0 ? 'none' : v.map((x) => formatChangeValue(field, x, currency, timeZone)).join(', ');
  return JSON.stringify(v);
}
