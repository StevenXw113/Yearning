import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import { queryTableList } from '@/apis/source';
import { inspectObject, type ObjectDetail } from '@/apis/objects';
import type { EngineDescriptor } from '@/apis/engines';
import Inspector from '../objectInspector.vue';
import Plan from '../executionPlan.vue';

vi.mock('@/apis/source', () => ({ queryTableList: vi.fn() }));
vi.mock('@/apis/objects', () => ({ inspectObject: vi.fn() }));
const global = { plugins: [Antd, i18n] };
const engine = (kind = 'mysql') => ({ kind, resource: kind === 'redis' ? 'key' : kind === 'mongodb' ? 'collection' : 'table', object_tabs: ['fields', 'constraints'] }) as EngineDescriptor;
const response = (rows: ObjectDetail['rows'], more = false) => ({ data: { code: 1200, payload: { rows, more } } });
function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}
enableAutoUnmount(afterEach);
beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(queryTableList).mockResolvedValue({ data: { code: 1200, payload: ['probe'] } } as never);
  vi.mocked(inspectObject).mockResolvedValue(response([{ field: 'id' }]) as never);
});

describe('object workspace request ownership', () => {
  it('cancels an old object list when switching data sources and ignores its late response', async () => {
    const old = deferred<ReturnType<typeof response>>();
    vi.mocked(queryTableList).mockReturnValueOnce(old.promise as never);
    const wrapper = mount(Inspector, { props: { sourceId: 'A', database: 'db', engine: engine() }, global });
    const signal = vi.mocked(queryTableList).mock.calls[0][3];
    await wrapper.setProps({ sourceId: 'B' });
    await flushPromises();
    expect(signal?.aborted).toBe(true);
    old.resolve(response([{ field: 'stale' }]));
    await flushPromises();
    expect(wrapper.findComponent({ name: 'ASelect' }).props('options')).toEqual([{ value: 'probe', label: 'probe' }]);
  });

  it.each(['mysql', 'postgres', 'mongodb', 'doris'])('cancels %s details and clears results on a source switch', async (kind) => {
    const old = deferred<ReturnType<typeof response>>();
    vi.mocked(inspectObject).mockReturnValueOnce(old.promise as never);
    const wrapper = mount(Inspector, { props: { sourceId: 'A', database: 'db', engine: engine(kind) }, global });
    await flushPromises();
    await wrapper.findComponent({ name: 'ASelect' }).vm.$emit('update:value', 'probe');
    await flushPromises();
    const signal = vi.mocked(inspectObject).mock.calls[0][1];
    await wrapper.setProps({ sourceId: 'B' });
    expect(signal?.aborted).toBe(true);
    old.resolve(response([{ field: 'stale-private-field' }]));
    await flushPromises();
    expect(wrapper.text()).not.toContain('stale-private-field');
    expect(wrapper.findComponent({ name: 'ATable' }).exists()).toBe(false);
  });

  it('shows metadata truncation and clears Redis previews on a source switch', async () => {
    const wrapper = mount(Inspector, { props: { sourceId: 'A', database: 'db', engine: engine() }, global });
    await flushPromises();
    vi.mocked(inspectObject).mockResolvedValue(response(Array.from({ length: 500 }, (_, id) => ({ field: String(id) })), true) as never);
    await wrapper.findComponent({ name: 'ASelect' }).vm.$emit('update:value', 'probe');
    await flushPromises();
    expect(wrapper.findComponent({ name: 'ATable' }).props('dataSource')).toHaveLength(500);
    expect(wrapper.text()).toContain(i18n.global.t('order.objects.limited'));
    await wrapper.setProps({ sourceId: 'redis', engine: { ...engine('redis'), object_tabs: ['preview'] } });
    await flushPromises();
    expect(wrapper.findComponent({ name: 'ATable' }).exists()).toBe(false);
    expect(wrapper.findComponent({ name: 'AInputSearch' }).exists()).toBe(true);
  });

  it('cancels replaced and closed plans, ignoring both late replies', async () => {
    const first = deferred<ReturnType<typeof response>>(), second = deferred<ReturnType<typeof response>>();
    vi.mocked(inspectObject).mockReturnValueOnce(first.promise as never).mockReturnValueOnce(second.promise as never);
    const wrapper = mount(Plan, { props: { sourceId: 'A', database: 'db' }, global });
    const api = wrapper.vm as unknown as { show: (sql: string) => Promise<void>; clear: () => void };
    const pending1 = api.show('SELECT 1');
    const signal1 = vi.mocked(inspectObject).mock.calls[0][1];
    const pending2 = api.show('SELECT 2');
    expect(signal1?.aborted).toBe(true);
    const signal2 = vi.mocked(inspectObject).mock.calls[1][1];
    await wrapper.setProps({ sourceId: 'B' });
    expect(signal2?.aborted).toBe(true);
    second.resolve(response([{ plan: 'stale 2' }])); first.resolve(response([{ plan: 'stale 1' }]));
    await Promise.all([pending1, pending2]); await flushPromises();
    expect(wrapper.find('section').exists()).toBe(false);
  });
});
