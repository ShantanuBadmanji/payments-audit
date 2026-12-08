import { api, isApiError } from './client';
import type { Profile } from './types';

export interface LoginInput {
  email: string;
  password: string;
}

export interface SignupInput {
  orgName: string;
  currency: string;
  timezone: string;
  displayName: string;
  email: string;
  password: string;
}

export const login = (input: LoginInput) => api<Profile>('/auth/login', { method: 'POST', body: input });

export const signup = (input: SignupInput) => api<Profile>('/auth/signup', { method: 'POST', body: input });

export const logout = () => api<void>('/auth/logout', { method: 'POST' });

/** Returns the signed-in profile, or null when there is no valid session. */
export async function fetchMe(): Promise<Profile | null> {
  try {
    return await api<Profile>('/me');
  } catch (e) {
    if (isApiError(e, 401)) return null;
    throw e;
  }
}
