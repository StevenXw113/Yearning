import { afterEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import { getRecordAxis } from '@/apis/record';
import RecordView from '../record.vue';

vi.mock('@/apis/record', () => ({ getRecordAxis: vi.fn() }));
vi.mock('@/components/pageHeader/pageHeader.vue', () => ({
  default: { template: '<header />' },
}));
vi.mock('../order.vue', () => ({
  default: { template: '<div class="orders" />' },
}));
vi.mock('../query.vue', () => ({ default: { template: '<div />' } }));
vi.mock('../archive.vue', () => ({ default: { template: '<div />' } }));
const chart = vi.hoisted(() => ({
  data: vi.fn(),
  scale: vi.fn(),
  axis: vi.fn(),
  interaction: vi.fn(),
  line: vi.fn().mockReturnThis(),
  point: vi.fn().mockReturnThis(),
  encode: vi.fn().mockReturnThis(),
  tooltip: vi.fn(),
  render: vi.fn(),
  destroy: vi.fn(),
}));
vi.mock('@antv/g2', () => ({
  Chart: class {
    constructor() {
      return chart;
    }
  },
}));

enableAutoUnmount(afterEach);
afterEach(() => vi.clearAllMocks());
const mountView = () =>
  mount(RecordView, { global: { plugins: [Antd, i18n] } });
function respond(payload: unknown) {
  vi.mocked(getRecordAxis).mockResolvedValueOnce({
    data: { code: 1200, payload },
  } as never);
}
const ddl = { time: '2026-12-20', type: '0', count: 2 };
const dml = { time: '2026-12-21', type: '1', count: 3 };

it.each([
  null,
  [],
  [
    { ...ddl, time: '0000-00-00' },
    { ...dml, count: 0 },
  ],
])(
  'keeps the audit tabs at the top for empty statistics: %j',
  async (payload) => {
    respond(payload);
    const w = mountView();
    await flushPromises();
    expect(
      w
        .get('.ant-card-body')
        .element.firstElementChild?.classList.contains('ant-tabs'),
    ).toBe(true);
    expect(w.findAll('[role="tab"]')).toHaveLength(3);
    expect(w.find('.orders').exists()).toBe(true);
    expect(chart.render).not.toHaveBeenCalled();
  },
);

it('plots real counts in date order and removes the chart on exit', async () => {
  respond([dml, { ...ddl, time: '0000-00-00' }, ddl]);
  const w = mountView();
  await vi.waitFor(() => expect(chart.render).toHaveBeenCalledOnce());
  expect(chart.data).toHaveBeenCalledWith([
    { ...ddl, type: 'DDL' },
    { ...dml, type: 'DML' },
  ]);
  expect(w.find('.record-trend').exists()).toBe(true);
  expect(w.text()).not.toMatch(/0000-00-00|\/per/);
  w.unmount();
  expect(chart.destroy).toHaveBeenCalledOnce();
});

it('keeps orders usable if loading the trend fails', async () => {
  vi.mocked(getRecordAxis).mockRejectedValueOnce(new Error('offline'));
  const w = mountView();
  await flushPromises();
  expect(w.find('.record-trend').exists()).toBe(false);
  expect(w.find('.orders').exists()).toBe(true);
});

it('removes the chart area if rendering fails', async () => {
  respond([ddl]);
  chart.render.mockRejectedValueOnce(new Error('render failed'));
  const w = mountView();
  await vi.waitFor(() => expect(chart.destroy).toHaveBeenCalledOnce());
  expect(w.find('.record-trend').exists()).toBe(false);
  expect(w.find('.orders').exists()).toBe(true);
});
