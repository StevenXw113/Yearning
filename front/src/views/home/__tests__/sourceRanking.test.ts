import { afterEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import { createRouter, createMemoryHistory } from 'vue-router';
import i18n from '@/lang';
import SourceRanking from '../sourceRanking.vue';
import Home from '../home.vue';
import { getTopContext } from '@/apis/dash';

vi.mock('@/apis/dash', () => ({
  getBannerContext: vi
    .fn()
    .mockResolvedValue({ data: { payload: { total_order: [] } } }),
  getTopContext: vi.fn(),
}));
vi.mock('@/apis/board', () => ({
  getBoardContext: vi.fn().mockResolvedValue({ data: { payload: '' } }),
}));

enableAutoUnmount(afterEach);
afterEach(() => {
  vi.clearAllMocks();
  i18n.global.locale.value = 'zh_CN';
});

const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }],
});
const plugins = [Antd, i18n, router];

describe('data source ranking', () => {
  it('shows the ten highest counts without mutating API data; bars use the leader as baseline', () => {
    const sources = Array.from({ length: 12 }, (_, i) => ({
      source: `source-${i}`,
      count: i + 1,
    }));
    const wrapper = mount(SourceRanking, {
      props: { sources },
      global: { plugins },
    });
    const rows = wrapper.findAll('tbody tr');
    expect(rows).toHaveLength(10);
    expect(rows[0].text()).toContain('source-11');
    expect(rows[9].text()).toContain('source-2');
    expect(sources[0].count).toBe(1);
    expect(wrapper.find('.ranking-summary').text()).toContain('75');
    expect(rows[0].find('.ranking-track span').attributes('style')).toContain(
      'scaleX(1)',
    );
    expect(rows[6].find('.ranking-track span').attributes('style')).toContain(
      'scaleX(0.5)',
    );
    expect(wrapper.findAll('thead th[scope="col"]')).toHaveLength(3);
    expect(wrapper.findAll('tbody th[scope="row"]')).toHaveLength(10);
  });

  it('keeps full names and exact formatted counts available without hover', () => {
    const source =
      'production-a-very-long-data-source-name-with-no-short-alias';
    const wrapper = mount(SourceRanking, {
      props: { sources: [{ source, count: 12345 }] },
      global: { plugins },
    });
    expect(wrapper.find('.ranking-name').text()).toBe(source);
    expect(wrapper.find('tbody .ranking-count').text()).toBe('12,345');
  });

  it('handles zero counts and missing names without invalid bar sizes', () => {
    const wrapper = mount(SourceRanking, {
      props: {
        sources: [
          { source: '', count: 0 },
          { source: 'invalid', count: NaN },
        ],
      },
      global: { plugins },
    });
    expect(wrapper.findAll('tbody tr')).toHaveLength(1);
    expect(wrapper.find('.ranking-name').text()).toBe('未命名数据源');
    expect(wrapper.find('.ranking-track span').attributes('style')).toContain(
      'scaleX(0)',
    );
  });

  it('distinguishes loading, failure and empty data, and exposes retry', async () => {
    const wrapper = mount(SourceRanking, {
      props: { sources: [], loading: true },
      global: { plugins },
    });
    expect(wrapper.find('section').attributes('aria-busy')).toBe('true');
    expect(wrapper.find('[role="status"]').text()).toContain('正在加载');
    expect(wrapper.text()).not.toContain('暂无工单数据');
    await wrapper.setProps({ loading: false, error: true });
    await wrapper.find('button').trigger('click');
    expect(wrapper.emitted('retry')).toHaveLength(1);
    expect(wrapper.text()).toContain('排行加载失败');
    await wrapper.setProps({ error: false });
    expect(wrapper.text()).toContain('暂无工单数据');
    expect(wrapper.find('table').exists()).toBe(false);
  });

  it('uses English labels when the app locale changes', () => {
    i18n.global.locale.value = 'en_US';
    const wrapper = mount(SourceRanking, {
      props: { sources: [] },
      global: { plugins },
    });
    expect(wrapper.text()).toContain('Top 10 data sources');
    expect(wrapper.text()).toContain('No change orders yet');
  });

  it('loads independently on the homepage and recovers from a failed API request', async () => {
    vi.mocked(getTopContext).mockRejectedValueOnce(new Error('offline'));
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.text()).toContain('排行加载失败');
    vi.mocked(getTopContext).mockResolvedValueOnce({
      data: { payload: [{ source: 'Recovered source', count: 15 }] },
    } as Awaited<ReturnType<typeof getTopContext>>);
    await wrapper.find('.ranking-retry').trigger('click');
    await flushPromises();
    expect(wrapper.find('.ranking-name').text()).toBe('Recovered source');
    expect(wrapper.text()).not.toContain('排行加载失败');
    expect(getTopContext).toHaveBeenCalledTimes(2);
  });

  it('treats a null API payload as empty data', async () => {
    vi.mocked(getTopContext).mockResolvedValueOnce({
      data: { payload: null },
    } as Awaited<ReturnType<typeof getTopContext>>);
    const wrapper = mount(Home, { global: { plugins } });
    await flushPromises();
    expect(wrapper.text()).toContain('暂无工单数据');
  });
});
