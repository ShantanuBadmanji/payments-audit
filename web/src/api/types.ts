// API shapes. Keep in sync with server/internal/models and services.

export type Permission =
  | 'org:read'
  | 'org:update'
  | 'users:read'
  | 'users:manage'
  | 'roles:manage'
  | 'customers:read'
  | 'customers:create'
  | 'customers:update'
  | 'customers:credit'
  | 'items:read'
  | 'items:write'
  | 'items:delete'
  | 'transactions:read'
  | 'transactions:create'
  | 'transactions:fulfill'
  | 'transactions:serve'
  | 'transactions:settle'
  | 'transactions:edit'
  | 'transactions:deprecate'
  | 'reports:read'
  | 'dashboard:read'
  | 'audit:read';

export interface Org {
  id: string;
  name: string;
  currency: string;
  timezone: string;
  ownerId: string;
  status: 'active' | 'suspended';
  createdAt: string;
  updatedAt: string;
}

export interface User {
  id: string;
  orgId?: string;
  email: string;
  displayName: string;
  roleIds: string[];
  disabled: boolean;
  superAdmin?: boolean;
  createdAt: string;
  updatedAt: string;
}

/** GET /me, and the body of login/signup/refresh. */
export interface Profile {
  user: User;
  org: Org | null;
  permissions: Permission[];
  isOwner: boolean;
  superAdmin: boolean;
}

/** Snapshot of another customer, embedded in associations. */
export interface CustomerRef {
  id: string;
  displayName: string;
  slug: string;
}

export interface Customer {
  id: string;
  orgId: string;
  displayName: string;
  slug: string;
  associations: CustomerRef[];
  tags: string[];
  /** Money the shop owes the customer, in the org currency's minor unit. */
  creditBalance: number;
  createdAt: string;
  createdBy: string;
  updatedAt: string;
  updatedBy: string;
}

/** Price is in the org currency's minor unit (cents for USD). */
export interface Item {
  id: string;
  orgId: string;
  name: string;
  slug: string;
  price: number;
  group: string;
  tags: string[];
  createdAt: string;
  createdBy: string;
  updatedAt: string;
  updatedBy: string;
}

/** List response. Pass nextCursor back as `after` for the next page. */
export interface Page<T> {
  items: T[];
  nextCursor?: string;
  /** A search stopped at its result limit. */
  truncated?: boolean;
}

export interface Facet {
  name: string;
  count: number;
}

export interface ItemFacets {
  groups: Facet[];
  tags: Facet[];
}

export type FulfillmentStatus = 'PENDING' | 'FULFILLED' | 'FAILED';

/** How a customer paid at billing (for the part credit didn't cover). */
export type PaymentMethod = 'CASH' | 'UPI';

/** One item on a transaction: an immutable snapshot of the item at sale time. */
export interface LineItem {
  lineId: string;
  itemId: string;
  name: string;
  price: number;
  group: string;
  tags: string[];
  quantity: number;
  fulfillmentStatus: FulfillmentStatus;
  /** The part of the order's credit that paid for this line (split in proportion to line value). */
  creditShare?: number;
  /** Handed over so far (FULFILLED lines from before partial delivery have 0: use `delivered`). */
  deliveredQty: number;
  /** Undelivered quantity that was closed as short and credited to the customer. */
  shortQty: number;
  /** An open request to close the rest as short, waiting for a cashier. */
  shortfall?: Shortfall;
  /** Why a cashier rejected the last request. */
  shortfallNote?: string;
  updatedAt: string;
  updatedBy: string;
  updatedByName: string;
}

export interface Shortfall {
  qty: number;
  reason: string;
  requestedAt: string;
  requestedBy: string;
  requestedByName: string;
}

/** Quantity handed over, however the line was recorded. */
export function delivered(l: LineItem): number {
  if (l.fulfillmentStatus === 'FULFILLED') return l.quantity - l.shortQty;
  if (l.fulfillmentStatus === 'FAILED') return 0;
  return l.deliveredQty;
}

/** Quantity still to hand over on a pending line. */
export function remaining(l: LineItem): number {
  return l.fulfillmentStatus === 'PENDING' ? l.quantity - l.deliveredQty : 0;
}

export type CreditKind = 'shortfall' | 'applied' | 'reversal' | 'adjust';

export interface CreditEntry {
  id: string;
  customerId: string;
  kind: CreditKind;
  /** Signed, minor units: positive adds credit. */
  amount: number;
  /** The customer's balance after this entry. */
  balance: number;
  txnId?: string;
  lineId?: string;
  reason?: string;
  createdAt: string;
  createdByName: string;
}

export interface Transaction {
  id: string;
  orgId: string;
  customer: CustomerRef;
  lineItems: LineItem[];
  currency: string;
  /** What was sold. Never changes after the sale. */
  total: number;
  /** Customer credit used to pay part of the total; they paid total - creditApplied. */
  creditApplied: number;
  /** How they paid the rest. Absent when credit covered everything, and on sales from before methods were recorded. */
  paymentMethod?: PaymentMethod;
  deprecated: boolean;
  deprecatedReason?: string;
  deprecatedAt?: string;
  deprecatedBy?: string;
  /** Increases on every change; send it back when editing. */
  version: number;
  createdAt: string;
  createdBy: string;
  createdByName: string;
  updatedAt: string;
  updatedBy: string;
  updatedByName: string;
}

export type AuditAction =
  | 'create'
  | 'update'
  | 'delete'
  | 'deprecate'
  | 'disable'
  | 'enable'
  | 'password-reset'
  | 'password-change'
  | 'transfer-ownership'
  | 'suspend'
  | 'reactivate'
  | 'short-request'
  | 'short-approve'
  | 'short-reject'
  | 'credit-adjust';

export type AuditEntity = 'customer' | 'item' | 'transaction' | 'user' | 'role' | 'org';

/**
 * One changed field. Values are display-ready (ids as hex, times as ISO
 * strings, embedded records by name); amounts are minor units.
 */
export interface FieldChange {
  field: string;
  before: unknown;
  after: unknown;
}

export interface AuditEntry {
  id: string;
  actorId: string;
  actorName: string;
  action: AuditAction;
  entity: AuditEntity;
  entityId: string;
  summary: string;
  at: string;
  changes: FieldChange[];
}
