import { beforeEach, expect, it, vi } from 'vitest';
import { request } from '../request';

const mocks = vi.hoisted(() => ({
  clearSession: vi.fn(),
  replace: vi.fn(),
  error: vi.fn(),
}));
vi.mock('@/store', () => ({
  pinia: {},
  useUserStore: () => ({
    account: { token: 'sso.fixture' },
    clearSession: mocks.clearSession,
  }),
}));
vi.mock('@/router', () => ({
  default: {
    currentRoute: { value: { name: 'home', fullPath: '/home' } },
    replace: mocks.replace,
  },
}));
vi.mock('@/config/antdApp', () => ({
  antdFeedback: { notification: { error: mocks.error } },
}));
vi.mock('@/lang', () => ({ default: { global: { t: (key: string) => key } } }));
beforeEach(() => vi.clearAllMocks());

async function unauthorized(data: unknown) {
  const error = { response: { status: 401, data } };
  await expect(
    request.get('/api/access', { adapter: () => Promise.reject(error) }),
  ).rejects.toBe(error);
}
it('does not discard a refreshable OIDC session or replay a passive request', async () => {
  await unauthorized({ error: 'activity_required' });
  expect(mocks.clearSession).not.toHaveBeenCalled();
  expect(mocks.replace).not.toHaveBeenCalled();
  expect(mocks.error).not.toHaveBeenCalled();
});
it('clears an expired session and leaves a manual login route', async () => {
  await unauthorized('invalid or expired jwt');
  expect(mocks.clearSession).toHaveBeenCalledOnce();
  expect(mocks.replace).toHaveBeenCalledWith({
    name: 'login',
    query: { returnTo: '/home' },
  });
});
