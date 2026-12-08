import type { Role, UserView } from '../api/admin';
import type { Permission } from '../api/types';

// Client-side mirrors of the server's guards, so the UI can explain why a
// control is off. The server enforces them regardless.

/** The union of the roles' permissions. */
export function permissionsOf(roleIds: string[], roles: Role[]): Set<Permission> {
  const out = new Set<Permission>();
  for (const r of roles) {
    if (roleIds.includes(r.id)) r.permissions.forEach((p) => out.add(p));
  }
  return out;
}

/** Permissions in perms that the caller doesn't hold. */
export function missing(perms: Iterable<Permission>, can: (p: Permission) => boolean): Permission[] {
  return [...perms].filter((p) => !can(p));
}

/**
 * Why the caller can't change target's roles or access, or null if they
 * can. Mirrors UserService.Update on the server.
 */
export function accessBlocker(
  target: UserView,
  meId: string,
  roles: Role[],
  can: (p: Permission) => boolean,
): string | null {
  if (target.id === meId) return "You can't change your own roles or disable yourself.";
  if (target.isOwner) return 'The owner always has full access. Transfer ownership first.';
  if (missing(permissionsOf(target.roleIds, roles), can).length > 0) {
    return `${target.displayName} has permissions you don't hold.`;
  }
  return null;
}
