import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import { createRouter, createMemoryHistory } from 'vue-router';
import i18n from '@/lang';
import { useMenuStore } from '@/store';
import Home from '../home.vue';
import ActivityTrend from '../activityTrend.vue';
import { getBannerContext, getTopContext } from '@/apis/dash';
import { getBoardContext } from '@/apis/board';
import type { DashboardBanner } from '@/apis/dash';
import * as html from '@/lib/sanitize';

vi.mock('@/apis/dash', () => ({
  getBannerContext: vi.fn(),
  getTopContext: vi.fn(),
}));
vi.mock('@/apis/board', () => ({ getBoardContext: vi.fn() }));
enableAutoUnmount(afterEach);
const router = createRouter({
  history: createMemoryHistory(),
  routes: [
    {
      path: '/server/order/:tp/detail/:work_id',
      name: 'assistant/order-detail',
      component: { template: '<div />' },
    },
    { path: '/:pathMatch(.*)*', component: { template: '<div />' } },
  ],
});
const plugins = [Antd, i18n, router, createPinia()];
const row = {
  work_id: '124',
  text: '更新库存字段',
  source: 'inventory',
  real_name: '李明',
  date: '2026-11-30 14:20',
  status: 2,
};
const banner: DashboardBanner = {
  roles: ['system_admin'],
  pending_reviews: [row],
  recent_changes: [
    { ...row, work_id: '125-1', status: 5, queue_state: 'blocked' },
  ],
  recent_queries: [
    { work_id: '52', text: '查看销售日报', status: 3, date: row.date },
  ],
  order: 12345,
  query: 500,
  source: 8,
  user: 12,
  self_dml: 7,
  self_ddl: 4,
  self_query: 9,
  self_audit: 2,
  window_days: 30,
  total_order: [
    { date: '2026-11-30', total_order: 4, total_query: 8 },
    { date: '2026-11-29', total_order: 12, total_query: 0 },
  ],
};
const bannerReply = (payload: DashboardBanner | null) =>
  ({ data: { payload } }) as Awaited<ReturnType<typeof getBannerContext>>;
const boardReply = (payload: string) =>
  ({ data: { payload } }) as Awaited<ReturnType<typeof getBoardContext>>;

beforeEach(() => {
  vi.mocked(getBannerContext).mockResolvedValue(bannerReply(banner));
  vi.mocked(getTopContext).mockResolvedValue({
    data: { payload: [] },
  } as unknown as Awaited<ReturnType<typeof getTopContext>>);
  vi.mocked(getBoardContext).mockResolvedValue(boardReply(''));
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.resetAllMocks();
  i18n.global.locale.value = 'zh_CN';
});

describe('homepage workspace', () => {
  it('separates all-time totals from personal window metrics and preserves zero values', async () => {
    vi.mocked(getBannerContext).mockResolvedValueOnce(
      bannerReply({ ...banner, query: 0 }),
    );
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.find('.dashboard-header').exists()).toBe(false);
    expect(wrapper.find('.dashboard-refresh').exists()).toBe(false);
    expect(wrapper.findAll('.metric-value').map((node) => node.text())).toEqual(
      ['12,345', '0', '8', '12'],
    );
    expect(wrapper.find('.period-label').text()).toBe('近 30 天');
    expect(wrapper.findAll('.work-switch span').map((n) => n.text())).toEqual([
      '2',
      '11',
      '9',
    ]);
    expect(wrapper.find('.work-switch [aria-pressed="true"]').text()).toContain(
      '待我审批',
    );
  });

  it('navigates by type and order ID without broadening the query scope', async () => {
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(
      wrapper.findAll('a.metric-row').map((n) => n.attributes('href')),
    ).toEqual([
      '/server/order/audit/list',
      '/server/query/list',
      '/manager/db',
      '/manager/members',
    ]);
    expect(wrapper.get('.open-order').attributes('href')).toBe(
      '/server/order/audit/detail/124?from=home',
    );
    expect(wrapper.get('.all-orders').attributes('href')).toBe(
      '/server/order/audit/list?status=2&days=30',
    );
    await wrapper.get('[data-section="queries"]').trigger('click');
    expect(wrapper.get('.open-order').attributes('href')).toBe(
      '/server/query/list?scope=mine&work_id=52',
    );
    expect(wrapper.get('.all-orders').attributes('href')).toBe(
      '/server/query/list?scope=mine&days=30',
    );
    await wrapper.get('[data-section="changes"]').trigger('click');
    expect(wrapper.get('.open-order').attributes('href')).toBe(
      '/server/order/common/detail/125-1?from=home',
    );
    expect(wrapper.get('.state').text()).toBe(
      i18n.global.t('order.queue.blocked'),
    );
    const links = wrapper.findAll('.breakdown a');
    expect(links.map((n) => n.attributes('href'))).toEqual([
      '/server/order/common/list?type=1&days=30',
      '/server/order/common/list?type=0&days=30',
    ]);
    await links[0].trigger('click');
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe(
      '/server/order/common/list?type=1&days=30',
    );
  });

  it('expands a single plain text preview and restores keyboard focus on Escape', async () => {
    vi.mocked(getBannerContext).mockResolvedValueOnce(
      bannerReply({
        ...banner,
        pending_reviews: [row, { ...row, work_id: '203', text: '<img src=x>' }],
      }),
    );
    const wrapper = mount(Home, {
      attachTo: document.body,
      global: { plugins },
    });
    await flushPromises();
    const [first, second] = wrapper.findAll('.preview-button');
    await first.trigger('click');
    expect(wrapper.get('#preview-124').isVisible()).toBe(true);
    await second.trigger('click');
    expect(first.attributes('aria-expanded')).toBe('false');
    expect(wrapper.get('#preview-203').text()).toContain('<img src=x>');
    expect(wrapper.find('.work-list img').exists()).toBe(false);
    await second.trigger('keydown', { key: 'Escape' });
    expect(second.attributes('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(second.element);
  });

  it('keeps tester actions scoped to queries and distinguishes an empty list', async () => {
    vi.mocked(getBannerContext).mockResolvedValueOnce(
      bannerReply({
        ...banner,
        roles: ['tester'],
        self_dml: 0,
        self_ddl: 0,
        self_query: 0,
        recent_queries: [],
      }),
    );
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.findAll('.work-switch button')).toHaveLength(1);
    expect(wrapper.find('.work-empty').text()).toBe('这段时间没有查询工单');
    expect(
      wrapper
        .find('a.metric-row,.start-change,[href="/manager/policy"]')
        .exists(),
    ).toBe(false);
    await wrapper.get('.start-query').trigger('click');
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/apply/list');
    expect(useMenuStore().activeKey).toBe('query');
  });

  it('opens the change tab for developers and never exposes reviews to them', async () => {
    vi.mocked(getBannerContext).mockResolvedValueOnce(
      bannerReply({ ...banner, roles: ['developer'] }),
    );
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.find('[data-section="reviews"]').exists()).toBe(false);
    expect(
      wrapper.get('[data-section="changes"]').attributes('aria-pressed'),
    ).toBe('true');
    await wrapper.get('.start-change').trigger('click');
    await flushPromises();
    expect(useMenuStore().activeKey).toBe('change');
  });

  it('finishes independent sections after a metrics failure and lets the user retry', async () => {
    vi.mocked(getBannerContext).mockRejectedValueOnce(new Error('offline'));
    vi.mocked(getBoardContext).mockResolvedValueOnce(
      boardReply('<p>Maintenance window</p>'),
    );
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.find('.dashboard-error').exists()).toBe(true);
    expect(
      wrapper.findAll('.metric-value').every((node) => node.text() === '—'),
    ).toBe(true);
    expect(wrapper.find('.board-content').text()).toBe('Maintenance window');
    expect(wrapper.find('.source-ranking').text()).toContain('暂无工单数据');
    expect(wrapper.findAll('[aria-busy="true"]')).toHaveLength(0);
    await wrapper.find('.dashboard-error button').trigger('click');
    await flushPromises();
    expect(wrapper.find('.dashboard-error').exists()).toBe(false);
    expect(wrapper.find('.metric-value').text()).toBe('12,345');
  });

  it('passes recovered announcements through the shared HTML sanitizer', async () => {
    vi.mocked(getBoardContext).mockRejectedValueOnce(new Error('offline'));
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.find('.board-panel').text()).toContain('公告加载失败');
    const sanitize = vi
      .spyOn(html, 'sanitizeHTML')
      .mockReturnValueOnce('<p>Notice</p>');
    vi.mocked(getBoardContext).mockResolvedValueOnce(
      boardReply(
        '<p>Notice</p><script>alert(1)</script><img src="x" onerror="alert(1)">',
      ),
    );
    await wrapper.find('.board-panel button').trigger('click');
    await flushPromises();
    expect(wrapper.find('.board-content').text()).toContain('Notice');
    expect(sanitize).toHaveBeenCalledWith(
      '<p>Notice</p><script>alert(1)</script><img src="x" onerror="alert(1)">',
    );
    expect(wrapper.find('.board-content script').exists()).toBe(false);
    expect(wrapper.find('.board-content').html()).not.toContain('onerror');
  });

  it('handles empty responses honestly without the removed refresh bar', async () => {
    vi.mocked(getBannerContext).mockResolvedValueOnce(bannerReply(null));
    vi.mocked(getBoardContext).mockResolvedValueOnce(boardReply('<p><br></p>'));
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(getBannerContext).toHaveBeenCalledTimes(1);
    expect(getBoardContext).toHaveBeenCalledTimes(1);
    expect(getTopContext).toHaveBeenCalledTimes(1);
    expect(wrapper.find('.dashboard-error').exists()).toBe(true);
    expect(wrapper.find('.board-empty').text()).toBe('暂无公告');
  });

  it('renders localized headings, time window and controls in English', async () => {
    i18n.global.locale.value = 'en_US';
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.find('#personal-heading').text()).toBe('My work');
    expect(wrapper.find('.period-label').text()).toBe('Last 30 days');
    expect(wrapper.find('.dashboard-refresh').exists()).toBe(false);
    expect(wrapper.find('.board-empty').text()).toBe('No announcements');
  });
});

describe('daily order activity', () => {
  it('sorts daily records without mutating API data and exposes exact counts in an accessible table', () => {
    const wrapper = mount(ActivityTrend, {
      props: { activity: banner.total_order! },
      global: { plugins },
    });
    expect(wrapper.findAll('tbody th').map((node) => node.text())).toEqual([
      '2026-11-29',
      '2026-11-30',
    ]);
    expect(
      wrapper
        .findAll('tbody tr')[0]
        .findAll('td')
        .map((node) => node.text()),
    ).toEqual(['12', '0']);
    expect(wrapper.find('.order-bar').attributes('style')).toContain(
      'scaleY(1)',
    );
    expect(wrapper.find('.query-bar').attributes('style')).toContain(
      'scaleY(0)',
    );
    expect(banner.total_order![0].date).toBe('2026-11-30');
    expect(wrapper.find('details summary').text()).toBe('查看每日明细');
  });

  it('keeps an all-zero chart valid and distinguishes missing activity from zero counts', async () => {
    const wrapper = mount(ActivityTrend, {
      props: {
        activity: [{ date: '2026-11-30', total_order: 0, total_query: NaN }],
      },
      global: { plugins },
    });
    expect(wrapper.find('.trend-empty').exists()).toBe(false);
    expect(wrapper.find('.order-bar').attributes('style')).toContain(
      'scaleY(0)',
    );
    expect(wrapper.find('.query-bar').attributes('style')).toContain(
      'scaleY(0)',
    );
    await wrapper.setProps({ activity: [] });
    expect(wrapper.find('.trend-empty').text()).toBe('暂无趋势数据');
  });
});
