import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ME_QUERY_KEY } from '../auth/AuthProvider';
import { api, query } from './client';
import type { AuditAction, AuditEntity, AuditEntry, Org, Page, Permission, User } from './types';

// Users, roles, org settings, the activity log and platform administration.

export interface UserView extends User {
  isOwner: boolean;
}

export interface Role {
  id: string;
  name: string;
  description: string;
  permissions: Permission[];
  /** Seeded at signup; can't be changed or deleted. */
  system: boolean;
  /** Users holding the role, disabled ones included. */
  userCount: number;
}

export interface PermissionInfo {
  key: Permission;
  group: string;
  description: string;
}

export interface NewUser {
  displayName: string;
  email: string;
  password: string;
  roleIds: string[];
}

export interface UserPatch {
  displayName?: string;
  roleIds?: string[];
  disabled?: boolean;
}

export interface RoleInput {
  name: string;
  description: string;
  permissions: Permission[];
}

export interface OrgPatch {
  name?: string;
  currency?: string;
  timezone?: string;
}

export interface ActivityFilter {
  entity: '' | AuditEntity;
  actorId: string;
  action: '' | AuditAction;
  /** YYYY-MM-DD in the org's timezone, inclusive; empty for no bound. */
  start: string;
  end: string;
}

export interface OrgSummary extends Org {
  ownerName: string;
  ownerEmail: string;
  userCount: number;
}

export interface OrgFilter {
  search: string;
  status: '' | 'active' | 'suspended';
}

export const adminKeys = {
  users: ['users'] as const,
  roles: ['roles'] as const,
  permissions: ['permissions'] as const,
  org: ['org'] as const,
  activity: (f: ActivityFilter) => ['audit', 'activity', f] as const,
  platform: ['platform'] as const,
  orgs: (f: OrgFilter) => ['platform', 'orgs', f] as const,
  orgUsers: (orgId: string) => ['platform', 'orgs', orgId, 'users'] as const,
};

export function useUsers(enabled = true) {
  return useQuery({
    queryKey: adminKeys.users,
    queryFn: ({ signal }) => api<Page<UserView>>('/users', { signal }),
    enabled,
  });
}

export function useRoles(enabled = true) {
  return useQuery({
    queryKey: adminKeys.roles,
    queryFn: ({ signal }) => api<Page<Role>>('/roles', { signal }),
    enabled,
  });
}

export function usePermissionCatalog() {
  return useQuery({
    queryKey: adminKeys.permissions,
    queryFn: ({ signal }) => api<PermissionInfo[]>('/permissions', { signal }),
    staleTime: Infinity,
  });
}

/** Invalidates what a user or role change can affect, including the signed-in profile. */
function useAdminMutation<V, R>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.users });
      void qc.invalidateQueries({ queryKey: adminKeys.roles });
      void qc.invalidateQueries({ queryKey: adminKeys.org });
      void qc.invalidateQueries({ queryKey: ['audit'] });
      void qc.invalidateQueries({ queryKey: ME_QUERY_KEY });
    },
  });
}

export const useCreateUser = () => useAdminMutation((u: NewUser) => api<UserView>('/users', { method: 'POST', body: u }));

export const useUpdateUser = () =>
  useAdminMutation(({ id, patch }: { id: string; patch: UserPatch }) =>
    api<UserView>(`/users/${id}`, { method: 'PATCH', body: patch }),
  );

export const useResetPassword = () =>
  useAdminMutation(({ id, password }: { id: string; password: string }) =>
    api<void>(`/users/${id}/password`, { method: 'POST', body: { password } }),
  );

export function useChangeOwnPassword() {
  return useMutation({
    mutationFn: (body: { currentPassword: string; newPassword: string }) =>
      api<void>('/me/password', { method: 'POST', body }),
  });
}

export const useSaveRole = () =>
  useAdminMutation(({ id, input }: { id?: string; input: RoleInput }) =>
    id ? api<Role>(`/roles/${id}`, { method: 'PATCH', body: input }) : api<Role>('/roles', { method: 'POST', body: input }),
  );

export const useDeleteRole = () => useAdminMutation((id: string) => api<void>(`/roles/${id}`, { method: 'DELETE' }));

export function useOrg() {
  return useQuery({ queryKey: adminKeys.org, queryFn: ({ signal }) => api<Org>('/org', { signal }) });
}

export const useUpdateOrg = () => useAdminMutation((patch: OrgPatch) => api<Org>('/org', { method: 'PATCH', body: patch }));

export const useTransferOwnership = () =>
  useAdminMutation((body: { newOwnerId: string; password: string }) =>
    api<Org>('/org/transfer-ownership', { method: 'POST', body }),
  );

export function useActivity(f: ActivityFilter) {
  return useInfiniteQuery({
    queryKey: adminKeys.activity(f),
    queryFn: ({ pageParam, signal }) =>
      api<Page<AuditEntry>>(`/audit${query({ ...f, after: pageParam, limit: 50 })}`, { signal }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
    placeholderData: keepPreviousData,
  });
}

// ---- Platform ----

export function useOrgs(f: OrgFilter) {
  return useInfiniteQuery({
    queryKey: adminKeys.orgs(f),
    queryFn: ({ pageParam, signal }) =>
      api<Page<OrgSummary>>(`/platform/orgs${query({ ...f, after: pageParam })}`, { signal }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
    placeholderData: keepPreviousData,
  });
}

export function useOrgUsers(orgId: string | null) {
  return useQuery({
    queryKey: adminKeys.orgUsers(orgId ?? ''),
    queryFn: ({ signal }) => api<Page<UserView>>(`/platform/orgs/${orgId}/users`, { signal }),
    enabled: orgId !== null,
  });
}

function usePlatformMutation<V, R>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => qc.invalidateQueries({ queryKey: adminKeys.platform }),
  });
}

export const useSetOrgStatus = () =>
  usePlatformMutation(({ id, status }: { id: string; status: 'active' | 'suspended' }) =>
    api<Org>(`/platform/orgs/${id}`, { method: 'PATCH', body: { status } }),
  );

export const usePlatformTransfer = () =>
  usePlatformMutation(({ orgId, newOwnerId }: { orgId: string; newOwnerId: string }) =>
    api<Org>(`/platform/orgs/${orgId}/transfer-ownership`, { method: 'POST', body: { newOwnerId } }),
  );
