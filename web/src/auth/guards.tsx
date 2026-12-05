import { Center, Loader } from '@mantine/core';
import type { ReactNode } from 'react';
import { Navigate, Outlet, useLocation } from 'react-router';
import type { Permission } from '../api/types';
import { canOpen } from '../app/nav';
import { ForbiddenPage } from '../pages/StatusPages';
import { useAuth } from './useAuth';

function FullPageLoader() {
  return (
    <Center h="100vh">
      <Loader aria-label="Loading" />
    </Center>
  );
}

/** Renders child routes only for signed-in users; others go to /login. */
export function RequireAuth() {
  const { status } = useAuth();
  const location = useLocation();
  if (status === 'loading') return <FullPageLoader />;
  if (status === 'anonymous') return <Navigate to="/login" replace state={{ from: location }} />;
  return <Outlet />;
}

/**
 * For /login and /signup: signed-in users are sent into the app, back to the
 * page RequireAuth bounced them from if there was one. This is the only
 * post-login redirect, so a successful login just stores the profile.
 */
export function RedirectIfAuthed() {
  const { status, can, profile } = useAuth();
  const location = useLocation();
  if (status === 'loading') return <FullPageLoader />;
  if (status === 'authenticated') {
    // After a sign-out on a shared counter device, `from` may be the previous
    // user's page; only return there if this user may open it.
    const from = (location.state as { from?: { pathname: string; search?: string } } | null)?.from;
    const ok = from && from.pathname !== '/login' && canOpen(from.pathname, can, Boolean(profile?.superAdmin));
    return <Navigate to={ok ? `${from.pathname}${from.search ?? ''}` : '/'} replace />;
  }
  return <Outlet />;
}

/** Shows a 403 page instead of children when a permission is missing. */
export function RequirePermission({ perm, children }: { perm?: Permission; children: ReactNode }) {
  const { can } = useAuth();
  if (perm && !can(perm)) return <ForbiddenPage />;
  return <>{children}</>;
}
