import { afterEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import { createMemoryHistory, createRouter, RouterView } from 'vue-router';
import i18n from '@/lang';
import QueryApp from '@/components/listApp/queryApp.vue';
import { querySourceList, type ISource } from '@/apis/source';
import { queryStatus, checkIsQuery, queryPostOrder } from '@/apis/query';

vi.mock('@/apis/source', () => ({ querySourceList: vi.fn() }));
vi.mock('@/apis/query', () => ({
  queryStatus: vi.fn(),
  checkIsQuery: vi.fn(),
  queryPostOrder: vi.fn(),
}));
vi.mock('@/apis/db', () => ({
  loadDBTypes: async () => [],
  dbTypeDescriptor: () => undefined,
}));
enableAutoUnmount(afterEach);
afterEach(() => vi.clearAllMocks());
const direct = { source: 'Test', source_id: 'test', test_exempt: true };
const standard = {
  source: 'Reporting',
  source_id: 'reports',
  test_exempt: false,
};
const ok = (payload: unknown) => ({ data: { code: 1200, payload } }) as any;
async function render(sources: ISource[], review = true, active = false) {
  vi.mocked(queryStatus).mockResolvedValue(ok(!active));
  vi.mocked(checkIsQuery).mockResolvedValue(
    ok({ status: review, export: true }),
  );
  vi.mocked(querySourceList).mockImplementation(async (type) =>
    ok(
      sources.filter((s) =>
        type === 'query_apply'
          ? !s.test_exempt
          : s.test_exempt || active || !review,
      ),
    ),
  );
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/apply/list', component: QueryApp },
      {
        path: '/apply/query',
        name: 'apply/query',
        component: { template: '<div class="query-workspace" />' },
      },
    ],
  });
  await router.push('/apply/list');
  const w = mount(RouterView, { global: { plugins: [Antd, i18n, router] } });
  await flushPromises();
  expect(w.find('.ant-result').exists()).toBe(false);
  expect(queryPostOrder).not.toHaveBeenCalled();
  return w;
}
it.each([true, false])(
  'shows only the direct source picker for test-only access, review=%s',
  async (review) => {
    const w = await render([direct], review);
    expect(w.find('h3').exists()).toBe(false);
    expect(w.get('.source-card').attributes('href')).toContain('/apply/query?');
    expect(w.find('form, button, .ant-empty').exists()).toBe(false);
    await w.get('.source-card').trigger('click');
    await flushPromises();
    expect(w.find('.query-workspace').exists()).toBe(true);
    expect(queryPostOrder).not.toHaveBeenCalled();
  },
);
it('keeps the approval form for other sources alongside direct access', async () => {
  const w = await render([direct, standard]);
  expect(w.findAll('.source-card')).toHaveLength(1);
  expect(w.get('.source-card').text()).toContain('Test');
  expect(w.get('form').text()).toContain('申请数据源');
  expect(w.get('form button').attributes('disabled')).toBeDefined();
});
it('starts a session only when selecting a non-test source without review', async () => {
  vi.mocked(queryPostOrder).mockResolvedValue(ok(null));
  const w = await render([direct, standard], false);
  expect(w.find('h3, form, button').exists()).toBe(false);
  const cards = w.findAll('.source-card');
  expect(cards).toHaveLength(2);
  expect(cards[1].text()).toContain('Reporting');
  await cards[1].trigger('click');
  await flushPromises();
  expect(queryPostOrder).toHaveBeenCalledTimes(1);
  expect(w.find('.query-workspace').exists()).toBe(true);
});
it('stays on the source picker if the required session cannot be created', async () => {
  vi.mocked(queryPostOrder).mockResolvedValue({ data: { code: 1400 } } as any);
  const w = await render([standard], false);
  await w.get('.source-card').trigger('click');
  await flushPromises();
  expect(queryPostOrder).toHaveBeenCalledTimes(1);
  expect(w.get('.source-card').text()).toContain('Reporting');
});
it('uses the available sources for an active session without another application', async () => {
  const w = await render([direct, standard], true, true);
  expect(w.findAll('.source-card')).toHaveLength(2);
  expect(w.find('form').exists()).toBe(false);
  expect(querySourceList).toHaveBeenCalledTimes(1);
  await w.findAll('.source-card')[1].trigger('click');
  await flushPromises();
  expect(w.find('.query-workspace').exists()).toBe(true);
  expect(queryPostOrder).not.toHaveBeenCalled();
});
it('shows an empty state if there are no sources', async () => {
  const w = await render([]);
  expect(w.get('.ant-empty').text()).toContain('暂无可用数据源');
  expect(w.find('form').exists()).toBe(false);
});
