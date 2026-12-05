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
  | 'items:read'
  | 'items:write'
  | 'items:delete'
  | 'transactions:read'
  | 'transactions:create'
  | 'transactions:fulfill'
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
