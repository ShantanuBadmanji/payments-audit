import type { OrgSummary, PermissionInfo, Role, UserView } from '../api/admin';
import type { AuditEntry, Permission } from '../api/types';

export const CATALOG: PermissionInfo[] = [
  { key: 'org:read', group: 'Organization', description: 'View organization settings' },
  { key: 'org:update', group: 'Organization', description: 'Change organization settings' },
  { key: 'users:read', group: 'Users & roles', description: 'View users' },
  { key: 'users:manage', group: 'Users & roles', description: 'Invite, edit and disable users' },
  { key: 'roles:manage', group: 'Users & roles', description: 'Create, edit and delete custom roles' },
  { key: 'customers:read', group: 'Customers', description: 'Search and view customers' },
  { key: 'customers:create', group: 'Customers', description: 'Create customers' },
  { key: 'customers:update', group: 'Customers', description: 'Edit customers' },
  { key: 'items:read', group: 'Items', description: 'View the item catalog' },
  { key: 'items:write', group: 'Items', description: 'Create and edit items' },
  { key: 'items:delete', group: 'Items', description: 'Delete items' },
  { key: 'transactions:read', group: 'Transactions', description: 'View transactions' },
  { key: 'transactions:create', group: 'Transactions', description: 'Record new transactions' },
  { key: 'transactions:fulfill', group: 'Transactions', description: 'Mark line items fulfilled or failed' },
  { key: 'transactions:edit', group: 'Transactions', description: 'Edit past transactions' },
  { key: 'transactions:deprecate', group: 'Transactions', description: 'Remove transactions' },
  { key: 'reports:read', group: 'Reporting', description: 'Run and export reports' },
  { key: 'dashboard:read', group: 'Reporting', description: 'View the dashboard' },
  { key: 'audit:read', group: 'Reporting', description: 'View the activity log' },
];

export const ALL_PERMISSIONS: Permission[] = CATALOG.map((p) => p.key);

export const CASHIER_PERMISSIONS: Permission[] = [
  'org:read',
  'customers:read',
  'customers:create',
  'items:read',
  'transactions:read',
  'transactions:create',
  'transactions:fulfill',
];

export function makeRole(overrides: Partial<Role> = {}): Role {
  return { id: 'r-custom', name: 'Custom', description: '', permissions: [], system: false, userCount: 0, ...overrides };
}

export function systemRoles(): Role[] {
  return [
    makeRole({ id: 'r-admin', name: 'Admin', description: 'Full access', permissions: ALL_PERMISSIONS, system: true, userCount: 2 }),
    makeRole({ id: 'r-cashier', name: 'Cashier', description: 'Billing staff', permissions: CASHIER_PERMISSIONS, system: true, userCount: 2 }),
  ];
}

export function makeUser(overrides: Partial<UserView> = {}): UserView {
  return {
    id: 'u9',
    orgId: 'o1',
    email: 'someone@example.com',
    displayName: 'Someone',
    roleIds: [],
    disabled: false,
    isOwner: false,
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

/** Me (u1, an admin), the owner, a cashier and a disabled cashier. */
export function staff(): UserView[] {
  return [
    makeUser({ id: 'u1', displayName: 'Cass Cashier', email: 'cass@example.com', roleIds: ['r-admin'] }),
    makeUser({ id: 'u0', displayName: 'Olive Owner', email: 'olive@example.com', roleIds: ['r-admin'], isOwner: true }),
    makeUser({ id: 'u2', displayName: 'Bob Till', email: 'bob@example.com', roleIds: ['r-cashier'] }),
    makeUser({ id: 'u3', displayName: 'Dan Gone', email: 'dan@example.com', roleIds: ['r-cashier'], disabled: true }),
  ];
}

export function makeEntry(overrides: Partial<AuditEntry> = {}): AuditEntry {
  return {
    id: 'a1',
    actorId: 'u0',
    actorName: 'Olive Owner',
    action: 'update',
    entity: 'item',
    entityId: 'i1',
    summary: 'Latte',
    at: '2026-03-08T04:30:00Z',
    changes: [{ field: 'price', before: 400, after: 450 }],
    ...overrides,
  };
}

export function makeOrgSummary(overrides: Partial<OrgSummary> = {}): OrgSummary {
  return {
    id: 'o1',
    name: 'Corner Café',
    currency: 'USD',
    timezone: 'Asia/Kolkata',
    ownerId: 'u0',
    status: 'active',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ownerName: 'Olive Owner',
    ownerEmail: 'olive@example.com',
    userCount: 4,
    ...overrides,
  };
}
