import { afterEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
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
  const w = mount(QueryApp, {
    global: {
      plugins: [Antd, i18n],
      stubs: {
        RouterLink: {
          props: ['to'],
          template: '<a :href="to.path"><slot/></a>',
        },
      },
    },
  });
  await flushPromises();
  expect(w.find('.ant-result').exists()).toBe(false);
  expect(queryPostOrder).not.toHaveBeenCalled();
  return w;
}
it.each([true, false])(
  'shows only the direct source picker for test-only access, review=%s',
  async (review) => {
    const w = await render([direct], review);
    expect(w.get('h3').text()).toContain('直接查询');
    expect(w.get('.source-card').attributes('href')).toBe('/apply/query');
    expect(w.find('form, button, .ant-empty').exists()).toBe(false);
  },
);
it('keeps the approval form for other sources alongside direct access', async () => {
  const w = await render([direct, standard]);
  expect(w.findAll('.source-card')).toHaveLength(1);
  expect(w.get('.source-card').text()).toContain('Test');
  expect(w.get('form').text()).toContain('申请数据源');
  expect(w.get('form button').attributes('disabled')).toBeDefined();
});
it('does not create an unaudited session until explicitly requested', async () => {
  vi.mocked(queryPostOrder).mockResolvedValue(ok(null));
  const w = await render([standard], false);
  await w.get('button').trigger('click');
  await flushPromises();
  expect(queryPostOrder).toHaveBeenCalledTimes(1);
  expect(w.get('.source-card').text()).toContain('Reporting');
});
it('uses the available sources for an active session without another application', async () => {
  const w = await render([direct, standard], true, true);
  expect(w.findAll('.source-card')).toHaveLength(2);
  expect(w.find('form').exists()).toBe(false);
  expect(querySourceList).toHaveBeenCalledTimes(1);
});
it('shows an empty state if there are no sources', async () => {
  const w = await render([]);
  expect(w.get('.ant-empty').text()).toContain('暂无可用数据源');
  expect(w.find('form').exists()).toBe(false);
});
