import {
  IconBuildingStore,
  IconCashRegister,
  IconHistory,
  IconLayoutDashboard,
  IconPackage,
  IconReceipt,
  IconReportAnalytics,
  IconSettings,
  IconShieldLock,
  IconUserCog,
  IconUsers,
  type Icon,
} from '@tabler/icons-react';
import type { Permission } from '../api/types';

export interface NavItem {
  path: string;
  label: string;
  icon: Icon;
  /** Permission needed to see the link and open the page. */
  perm?: Permission;
  /** Only for platform super admins (they never see tenant pages). */
  platform?: boolean;
  /** Plan phase that delivers the page; pages not built yet show a notice. */
  phase: number;
}

// Single source for the sidebar and the route table, so a link is shown
// exactly when its page would let the user in.
export const NAV_ITEMS: NavItem[] = [
  { path: '/counter', label: 'Counter', icon: IconCashRegister, perm: 'transactions:create', phase: 3 },
  { path: '/transactions', label: 'Transactions', icon: IconReceipt, perm: 'transactions:read', phase: 3 },
  { path: '/customers', label: 'Customers', icon: IconUsers, perm: 'customers:read', phase: 2 },
  { path: '/items', label: 'Items', icon: IconPackage, perm: 'items:read', phase: 2 },
  { path: '/dashboard', label: 'Dashboard', icon: IconLayoutDashboard, perm: 'dashboard:read', phase: 5 },
  { path: '/reports', label: 'Reports', icon: IconReportAnalytics, perm: 'reports:read', phase: 5 },
  { path: '/activity', label: 'Activity log', icon: IconHistory, perm: 'audit:read', phase: 6 },
  { path: '/users', label: 'Users', icon: IconUserCog, perm: 'users:read', phase: 6 },
  { path: '/roles', label: 'Roles', icon: IconShieldLock, perm: 'roles:manage', phase: 6 },
  { path: '/settings', label: 'Settings', icon: IconSettings, perm: 'org:read', phase: 6 },
  { path: '/platform', label: 'Organizations', icon: IconBuildingStore, platform: true, phase: 6 },
];

function allowed(i: NavItem, can: (p: Permission) => boolean, superAdmin: boolean): boolean {
  return i.platform ? superAdmin : !superAdmin && (!i.perm || can(i.perm));
}

export function visibleNav(can: (p: Permission) => boolean, superAdmin: boolean): NavItem[] {
  return NAV_ITEMS.filter((i) => allowed(i, can, superAdmin));
}

/** Whether the user may open pathname (paths outside the nav are open). */
export function canOpen(pathname: string, can: (p: Permission) => boolean, superAdmin: boolean): boolean {
  const item = NAV_ITEMS.find((i) => pathname === i.path || pathname.startsWith(`${i.path}/`));
  return !item || allowed(item, can, superAdmin);
}
