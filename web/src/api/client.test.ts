import { afterEach, describe, expect, it, vi } from 'vitest';
import { mockFetch } from '../test/utils';
import { api, ApiError, setUnauthorizedHandler } from './client';

afterEach(() => setUnauthorizedHandler(null));

describe('api client', () => {
  it('returns JSON on success and sends JSON bodies', async () => {
    const fetchMock = mockFetch({ 'POST /things': (b) => ({ status: 201, body: { got: b } }) });
    await expect(api('/things', { method: 'POST', body: { a: 1 } })).resolves.toEqual({ got: { a: 1 } });
    const init = fetchMock.mock.calls[0][1] as RequestInit;
    expect(init.credentials).toBe('include');
    expect(init.headers).toEqual({ 'Content-Type': 'application/json' });
  });

  it('turns error bodies into ApiError with field messages', async () => {
    mockFetch({ 'POST /x': () => ({ status: 400, body: { error: 'validation failed', fields: { email: 'is required' } } }) });
    const err = await api('/x', { method: 'POST', body: {} }).catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 400, message: 'validation failed', fields: { email: 'is required' } });
  });

  it('refreshes once on 401 and retries', async () => {
    let calls = 0;
    const fetchMock = mockFetch({
      'GET /me': () => (++calls === 1 ? { status: 401, body: { error: 'expired' } } : { status: 200, body: { ok: true } }),
      'POST /auth/refresh': () => ({ status: 200, body: {} }),
    });
    await expect(api('/me')).resolves.toEqual({ ok: true });
    const paths = fetchMock.mock.calls.map((c) => c[0]);
    expect(paths).toEqual(['/api/v1/me', '/api/v1/auth/refresh', '/api/v1/me']);
  });

  it('shares one refresh between concurrent 401s', async () => {
    const seen: Record<string, number> = {};
    const fetchMock = mockFetch({
      'GET /a': () => ((seen.a = (seen.a ?? 0) + 1) === 1 ? { status: 401 } : { status: 200, body: 'a' }),
      'GET /b': () => ((seen.b = (seen.b ?? 0) + 1) === 1 ? { status: 401 } : { status: 200, body: 'b' }),
      'POST /auth/refresh': () => ({ status: 200 }),
    });
    await expect(Promise.all([api('/a'), api('/b')])).resolves.toEqual(['a', 'b']);
    expect(fetchMock.mock.calls.filter((c) => String(c[0]).endsWith('/auth/refresh'))).toHaveLength(1);
  });

  it('signals unauthorized when the session is gone', async () => {
    const onUnauthorized = vi.fn();
    setUnauthorizedHandler(onUnauthorized);
    mockFetch({
      'GET /me': () => ({ status: 401, body: { error: 'authentication required' } }),
      'POST /auth/refresh': () => ({ status: 401, body: { error: 'session expired' } }),
    });
    await expect(api('/me')).rejects.toMatchObject({ status: 401 });
    expect(onUnauthorized).toHaveBeenCalledOnce();
  });

  it('does not refresh-loop on auth endpoints', async () => {
    const fetchMock = mockFetch({ 'POST /auth/login': () => ({ status: 401, body: { error: 'invalid email or password' } }) });
    await expect(api('/auth/login', { method: 'POST', body: {} })).rejects.toMatchObject({ status: 401 });
    expect(fetchMock).toHaveBeenCalledOnce();
  });
});
