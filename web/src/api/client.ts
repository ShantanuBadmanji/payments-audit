// Minimal fetch wrapper for the PAMS API.
//
// Auth lives in HttpOnly cookies the page can't read. When a request gets a
// 401 the client refreshes the session once (one refresh at a time, shared
// by all callers) and retries the request. The retry happens even when the
// refresh fails, because another tab may already have rotated the cookies.

export const API_BASE = '/api/v1';

export class ApiError extends Error {
  readonly status: number;
  readonly fields: Record<string, string>;
  /** Machine-readable hints, e.g. `suggestion` after a slug conflict. */
  readonly details: Record<string, unknown>;

  constructor(
    status: number,
    message: string,
    fields: Record<string, string> = {},
    details: Record<string, unknown> = {},
  ) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.fields = fields;
    this.details = details;
  }
}

export function isApiError(e: unknown, status?: number): e is ApiError {
  return e instanceof ApiError && (status === undefined || e.status === status);
}

/** Builds "?a=1&b=2" from params, skipping undefined and empty values. */
export function query(params: Record<string, string | number | undefined>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : '';
}

type Method = 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE';

export interface RequestOptions {
  method?: Method;
  body?: unknown;
  signal?: AbortSignal;
}

let refreshing: Promise<boolean> | null = null;
let onUnauthorized: (() => void) | null = null;

/** Registers a callback for when the session is definitely gone. */
export function setUnauthorizedHandler(fn: (() => void) | null) {
  onUnauthorized = fn;
}

function refreshSession(): Promise<boolean> {
  refreshing ??= fetch(`${API_BASE}/auth/refresh`, { method: 'POST', credentials: 'include' })
    .then((r) => r.ok)
    .catch(() => false)
    .finally(() => {
      refreshing = null;
    });
  return refreshing;
}

async function toApiError(res: Response): Promise<ApiError> {
  let message = res.statusText || `Request failed (${res.status})`;
  let fields: Record<string, string> = {};
  let details: Record<string, unknown> = {};
  try {
    const body = (await res.json()) as {
      error?: string;
      fields?: Record<string, string>;
      details?: Record<string, unknown>;
    };
    if (body.error) message = body.error;
    if (body.fields) fields = body.fields;
    if (body.details) details = body.details;
  } catch {
    // Non-JSON error body (e.g. proxy error page); keep the status text.
  }
  return new ApiError(res.status, message, fields, details);
}

export async function api<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const { method = 'GET', body, signal } = opts;
  const send = () =>
    fetch(`${API_BASE}${path}`, {
      method,
      credentials: 'include',
      signal,
      headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });

  let res = await send();
  if (res.status === 401 && !path.startsWith('/auth/')) {
    await refreshSession();
    res = await send();
    if (res.status === 401) onUnauthorized?.();
  }
  if (!res.ok) throw await toApiError(res);
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}
