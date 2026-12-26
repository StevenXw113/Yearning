import { afterEach, expect, it, vi } from 'vitest';
import { COMMON_URI, request } from '@/config/request';
import { listProviders, listSessions, sendAssistantTurn } from '../assistant';
import { querySourceList } from '../source';

vi.mock('@/config/antdApp', () => ({ antdFeedback: {} }));
vi.mock('@/router', () => ({ default: {} }));
vi.mock('@/lang', () => ({ default: { global: { t: vi.fn() } } }));
vi.mock('@/store', () => ({
  pinia: {},
  useUserStore: () => ({ account: { token: 'fixture' } }),
}));

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('uses the unversioned business and assistant paths', async () => {
  expect(COMMON_URI).toBe('/api');
  const get = vi.spyOn(request, 'get').mockResolvedValue({
    data: { code: 1200, payload: [] },
  });
  await querySourceList('query');
  await listSessions();
  await listProviders();
  expect(get.mock.calls.map(([url]) => url)).toEqual([
    '/api/fetch/source',
    '/api/ai-assistant/sessions',
    '/api/ai-assistant/admin/providers',
  ]);
});

it('keeps the bearer token on the assistant event stream', async () => {
  const post = vi.fn().mockResolvedValue(
    new Response('data: [DONE]\n\n', {
      headers: { 'Content-Type': 'text/event-stream' },
    }),
  );
  vi.stubGlobal('fetch', post);
  await sendAssistantTurn(
    'a/b',
    {
      task: 'platform_help',
      message: 'help',
      source_id: '',
      data_base: '',
      table: '',
      operation: 'select',
      sql: '',
      explain: '',
      values: {},
      filters: {},
      select_columns: [],
    },
    vi.fn(),
    new AbortController().signal,
  );
  expect(post).toHaveBeenCalledWith(
    '/api/ai-assistant/sessions/a%2Fb/messages',
    expect.objectContaining({
      method: 'POST',
      headers: expect.objectContaining({ Authorization: 'Bearer fixture' }),
    }),
  );
});
