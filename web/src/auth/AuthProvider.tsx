import { useQuery, useQueryClient } from '@tanstack/react-query';
import { createContext, useCallback, useEffect, useMemo, type ReactNode } from 'react';
import { fetchMe, logout as apiLogout } from '../api/auth';
import { setUnauthorizedHandler } from '../api/client';
import type { Permission, Profile } from '../api/types';

export const ME_QUERY_KEY = ['me'] as const;

export interface AuthContextValue {
  status: 'loading' | 'authenticated' | 'anonymous';
  profile: Profile | null;
  /** True when the signed-in user holds the permission. */
  can: (perm: Permission) => boolean;
  /** Store the profile returned by login/signup. */
  setProfile: (p: Profile | null) => void;
  logout: () => Promise<void>;
}

export const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient();
  const me = useQuery({ queryKey: ME_QUERY_KEY, queryFn: fetchMe, staleTime: 5 * 60_000 });
  const profile = me.data ?? null;

  const setProfile = useCallback(
    (p: Profile | null) => {
      if (p === null) {
        // Drop every cached query so no data from the previous session lingers.
        qc.removeQueries({ predicate: (q) => q.queryKey[0] !== ME_QUERY_KEY[0] });
      }
      qc.setQueryData(ME_QUERY_KEY, p);
    },
    [qc],
  );

  // When the API reports the session is gone, fall back to the login screen.
  useEffect(() => {
    setUnauthorizedHandler(() => setProfile(null));
    return () => setUnauthorizedHandler(null);
  }, [setProfile]);

  const logout = useCallback(async () => {
    try {
      await apiLogout();
    } finally {
      setProfile(null);
    }
  }, [setProfile]);

  const value = useMemo<AuthContextValue>(() => {
    const perms = new Set(profile?.permissions ?? []);
    return {
      status: me.isPending ? 'loading' : profile ? 'authenticated' : 'anonymous',
      profile,
      can: (perm) => perms.has(perm),
      setProfile,
      logout,
    };
  }, [me.isPending, profile, setProfile, logout]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
