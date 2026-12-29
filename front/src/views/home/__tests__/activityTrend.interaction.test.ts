import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import { createRouter, createMemoryHistory } from 'vue-router';
import { AxiosHeaders } from 'axios';
import i18n from '@/lang';
import ActivityTrend from '../activityTrend.vue';
import Home from '../home.vue';
import { getBannerContext, getTopContext } from '@/apis/dash';
import { getBoardContext } from '@/apis/board';

vi.mock('@/apis/dash', () => ({
  getBannerContext: vi.fn(),
  getTopContext: vi.fn(),
}));
vi.mock('@/apis/board', () => ({ getBoardContext: vi.fn() }));

const activity = [
  { date: '2026-11-29', total_order: 12, total_query: 0 },
  { date: '2026-11-30', total_order: 4, total_query: 8 },
];
const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }],
});
const plugins = [Antd, i18n, router, createPinia()];
const response = <T>(payload: T) => ({
  data: { payload },
  status: 200,
  statusText: 'OK',
  headers: new AxiosHeaders(),
  config: { headers: new AxiosHeaders() },
});
const renderChart = () =>
  mount(ActivityTrend, { props: { activity }, global: { plugins } });
enableAutoUnmount(afterEach);
beforeEach(() => {
  vi.mocked(getBannerContext).mockResolvedValue(
    response({
      roles: ['tester'],
      pending_reviews: null,
      recent_changes: [],
      recent_queries: [],
      order: 16,
      query: 8,
      source: 0,
      user: 0,
      self_dml: 0,
      self_ddl: 0,
      self_query: 0,
      self_audit: 0,
      window_days: 30,
      total_order: activity,
    }),
  );
  vi.mocked(getTopContext).mockResolvedValue(response([]));
  vi.mocked(getBoardContext).mockResolvedValue(response(''));
});
afterEach(() => {
  vi.resetAllMocks();
  i18n.global.locale.value = 'zh_CN';
});

describe('interactive order activity', () => {
  it('toggles series, rescales visible bars and keeps at least one series visible', async () => {
    const w = renderChart();
    const toggles = w.findAll('.series-toggle');
    await w.find('.order-bar').trigger('click');
    await toggles[0].trigger('click');
    expect(w.find('.order-bar').exists()).toBe(false);
    expect(w.findAll('thead th')).toHaveLength(2);
    expect(w.find('.trend-day-button').attributes('aria-label')).toBe(
      '2026-11-29 · 查询工单 0',
    );
    expect(w.findAll('.trend-selection dd').map((n) => n.text())).toEqual([
      '0',
    ]);
    expect(w.findAll('.query-bar')[1].attributes('style')).toContain(
      'scaleY(1)',
    );
    expect(toggles[1].attributes('disabled')).toBeDefined();
    await toggles[0].trigger('click');
    await toggles[1].trigger('click');
    expect(w.find('.query-bar').exists()).toBe(false);
    expect(w.findAll('.trend-selection dd').map((n) => n.text())).toEqual([
      '12',
    ]);
    expect(toggles[0].attributes('disabled')).toBeDefined();
    await toggles[1].trigger('click');
    expect(w.find('.query-bar').exists()).toBe(true);
    expect(w.find('.order-bar').exists()).toBe(true);
  });

  it('shares series visibility between the homepage and enlarged chart', async () => {
    const w = mount(Home, { attachTo: document.body, global: { plugins } });
    await flushPromises();
    await w.findAll('.series-toggle')[1].trigger('click');
    await w.find('.trend-expand').trigger('click');
    await flushPromises();
    const charts = w.findAllComponents(ActivityTrend);
    const large = charts.find((chart) => chart.props('expanded'))!;
    expect(large.find('.query-bar').exists()).toBe(false);
    await large.findAll('.series-toggle')[1].trigger('click');
    expect(charts.every((chart) => chart.find('.query-bar').exists())).toBe(
      true,
    );
  });

  it('selects a bar and shows the exact date and both counts including zero', async () => {
    const w = renderChart();
    expect(w.find('.trend-selection').exists()).toBe(false);
    await w.find('.order-bar').trigger('click');
    expect(w.find('.trend-day-button').attributes('aria-pressed')).toBe('true');
    expect(w.find('.trend-selection time').text()).toBe('2026-11-29');
    expect(w.findAll('.trend-selection dd').map((n) => n.text())).toEqual([
      '12',
      '0',
    ]);
    expect(w.find('.trend-pulse').exists()).toBe(true);
  });

  it('replays the click animation without replacing the focused button', async () => {
    const w = renderChart();
    const button = w.find('.trend-day-button');
    await button.trigger('click');
    const pulse = w.find('.trend-pulse').element;
    const control = button.element;
    await button.trigger('click');
    expect(w.find('.trend-pulse').element).not.toBe(pulse);
    expect(w.find('.trend-day-button').element).toBe(control);
    expect(w.find('.trend-selection time').text()).toBe('2026-11-29');
  });

  it('switches selected days and keeps the selected values current after refresh', async () => {
    const w = renderChart();
    await w.findAll('.query-bar')[1].trigger('click');
    expect(w.findAll('.trend-day-button')[0].attributes('aria-pressed')).toBe(
      'false',
    );
    expect(w.findAll('.trend-day-button')[1].attributes('aria-pressed')).toBe(
      'true',
    );
    expect(w.findAll('.trend-selection dd').map((n) => n.text())).toEqual([
      '4',
      '8',
    ]);
    await w.setProps({
      activity: [{ ...activity[1], total_order: 25, total_query: 13 }],
    });
    expect(w.findAll('.trend-selection dd').map((n) => n.text())).toEqual([
      '25',
      '13',
    ]);
    await w.setProps({ activity: [activity[0]] });
    expect(w.find('.trend-selection time').exists()).toBe(false);
    expect(w.find('.trend-selection').exists()).toBe(false);
  });

  it('offers native keyboard controls with readable labels and selects zero-height bars', async () => {
    const w = renderChart();
    const button = w.find('.trend-day-button');
    expect(button.attributes('type')).toBe('button');
    expect(button.attributes('aria-label')).toBe(
      '2026-11-29 · 变更工单 12 · 查询工单 0',
    );
    expect(button.element.closest('[aria-hidden="true"]')).toBeNull();
    await w.find('.query-bar').trigger('click');
    expect(w.find('.selection-query dd').text()).toBe('0');
  });

  it('renders localized labels and uses the same data in the enlarged chart', async () => {
    i18n.global.locale.value = 'en_US';
    const w = mount(ActivityTrend, {
      props: { activity, expanded: true },
      global: { plugins },
    });
    expect(w.classes()).toContain('trend-expanded');
    await w.find('.trend-day-button').trigger('click');
    expect(w.find('.trend-selection').text()).toContain('Change orders');
    expect(w.find('.trend-selection').text()).toContain('Query orders');
    expect(w.findAll('.trend-selection dd').map((n) => n.text())).toEqual([
      '12',
      '0',
    ]);
  });

  it('opens a large chart from the header icon and shares the selected date', async () => {
    const w = mount(Home, { attachTo: document.body, global: { plugins } });
    await flushPromises();
    await w.find('.order-bar').trigger('click');
    await w.find('.trend-expand').trigger('click');
    await flushPromises();
    const modal = w.findComponent({ name: 'AModal' });
    expect(modal.props('open')).toBe(true);
    expect(modal.props('width')).toBe(960);
    expect(w.find('.trend-expand').attributes('aria-expanded')).toBe('true');
    const large = w
      .findAllComponents(ActivityTrend)
      .find((chart) => chart.props('expanded'))!;
    expect(large.find('.trend-selection time').text()).toBe('2026-11-29');
    await large.findAll('.trend-day-button')[1].trigger('click');
    expect(w.find('.trend-selection time').text()).toBe('2026-11-30');
    modal.vm.$emit('update:open', false);
    await flushPromises();
    expect(w.find('.trend-expand').attributes('aria-expanded')).toBe('false');
  });

  it('disables the enlargement action when overview data fails to load', async () => {
    vi.mocked(getBannerContext).mockRejectedValueOnce(new Error('offline'));
    const w = mount(Home, { global: { plugins } });
    expect(w.find('.trend-expand').attributes('disabled')).toBeDefined();
    await flushPromises();
    expect(w.find('.trend-expand').attributes('disabled')).toBeDefined();
    expect(w.findComponent({ name: 'AModal' }).props('open')).toBe(false);
  });
});
