import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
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
const plugins = [Antd, i18n];
const banner: DashboardBanner = {
  order: 12345,
  query: 500,
  source: 8,
  user: 12,
  self_dml: 7,
  self_ddl: 4,
  self_query: 9,
  self_audit: 2,
  window_days: 90,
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
    expect(wrapper.find('h1').text()).toBe('数据概览');
    expect(wrapper.findAll('.metric-value').map((node) => node.text())).toEqual(
      ['12,345', '0', '8', '12'],
    );
    expect(wrapper.find('.period-label').text()).toBe('近 90 天');
    expect(
      wrapper.findAll('.personal-metrics dd').map((node) => node.text()),
    ).toEqual(['7', '4', '9', '2']);
    expect(wrapper.findAll('.metric-card .ant-progress')).toHaveLength(0);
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

  it('refreshes all three data sections once, and handles empty responses honestly', async () => {
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    vi.mocked(getBannerContext).mockResolvedValueOnce(bannerReply(null));
    vi.mocked(getBoardContext).mockResolvedValueOnce(boardReply('<p><br></p>'));
    await wrapper.find('.dashboard-refresh').trigger('click');
    await flushPromises();
    expect(getBannerContext).toHaveBeenCalledTimes(2);
    expect(getBoardContext).toHaveBeenCalledTimes(2);
    expect(getTopContext).toHaveBeenCalledTimes(2);
    expect(wrapper.find('.dashboard-error').exists()).toBe(true);
    expect(wrapper.find('.board-empty').text()).toBe('暂无公告');
  });

  it('renders localized headings, time window and controls in English', async () => {
    i18n.global.locale.value = 'en_US';
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.find('h1').text()).toBe('Overview');
    expect(wrapper.find('.period-label').text()).toBe('Last 90 days');
    expect(wrapper.find('.dashboard-refresh').text()).toBe('Refresh');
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
