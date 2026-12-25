import i18n from '@/lang';
import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils';
import Antd, { Select } from 'ant-design-vue';
import { request } from '@/config/request';
import TaskList from '../autotaskTable.vue';
import Editor from '../autotaskModal.vue';

vi.mock('@/config/request', () => ({
  COMMON_URI: '/api/v2',
  request: { get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() },
}));
vi.mock('@/config/antdApp', () => ({
  antdFeedback: { message: { success: vi.fn() } },
}));
enableAutoUnmount(afterEach);
const global = {
  plugins: [Antd, i18n],
  stubs: {
    AModal: {
      props: { open: Boolean },
      template: `<aside v-if="open"><slot/><button class="ok" @click="$emit('ok')">OK</button><button class="cancel" @click="$emit('cancel')">Cancel</button></aside>`,
    },
  },
};
const operations: import('@/apis/autotask').TaskOperation[] = [
  { value: 0, label: 'INSERT', group: 'data', engines: [0, 1] },
  { value: 1, label: 'UPDATE', group: 'data', engines: [0, 1] },
  { value: 4, label: 'UPSERT', group: 'compound', engines: [0, 1] },
  { value: 5, label: 'REPLACE', group: 'compound', engines: [0] },
  { value: 6, label: 'MERGE', group: 'compound', engines: [1] },
  { value: 10, label: 'SET', group: 'key', engines: [3] },
];
const sources = [
  { source_id: 'warehouse', source: '库存', idc: '开发', db_type: 0 },
  { source_id: 'pg', source: '订单', idc: '开发', db_type: 1 },
  { source_id: 'redis', source: '缓存', idc: '开发', db_type: 3 },
];
const task = {
  id: 4,
  task_id: 'saved',
  name: '库存同步',
  source_id: 'warehouse',
  source: '库存',
  idc: '开发',
  data_base: 'app',
  table: 'stock',
  tp: 1,
  status: 0,
  affect_rows: 0,
};
const ok = (payload: unknown) => ({ data: { code: 1200, payload } });
beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(request.put).mockResolvedValue(
    ok({ operations, page: 1, data: [task] }),
  );
  vi.mocked(request.get).mockResolvedValue(ok(sources));
});

describe('automation task operation and scope', () => {
  it('preserves INSERT and disabled when both filters are zero', async () => {
    const w = mount(TaskList, { global });
    await flushPromises();
    expect(w.get('.task-row').text()).toContain('UPDATE');
    for (const select of w.findAllComponents(Select).slice(0, 2)) {
      select.vm.$emit('update:value', 0);
      select.vm.$emit('change', 0);
      await flushPromises();
    }
    expect(vi.mocked(request.put).mock.lastCall?.[1]).toMatchObject({
      current: 1,
      expr: { tp: 0, status: 0 },
    });
  });
  it('confirms the exact operation and does not switch state on failure', async () => {
    const w = mount(TaskList, { global });
    await flushPromises();
    const toggle = w.get('.task-row [role=switch]');
    await toggle.trigger('click');
    expect(w.get('aside').text()).toContain('UPDATE');
    expect(request.post).not.toHaveBeenCalled();
    vi.mocked(request.post).mockResolvedValue({
      data: { code: 5555, text: '未保存' },
    });
    await w.get('.ok').trigger('click');
    await flushPromises();
    expect(vi.mocked(request.post).mock.calls[0][1]).toEqual({
      tp: 'active',
      task: { id: 4, task_id: 'saved', status: 1 },
    });
    expect(w.get('aside').text()).toContain('未保存');
    expect(toggle.attributes('aria-checked')).toBe('false');
  });
  it('edits UPDATE to INSERT without changing the saved source or leaking fields into a new task', async () => {
    const w = mount(Editor, { global, props: { operations } });
    w.vm.open(task);
    await flushPromises();
    const type = w.findAllComponents(Select)[4];
    expect(type.props('value')).toBe(1);
    type.vm.$emit('update:value', 0);
    await flushPromises();
    vi.mocked(request.post).mockResolvedValue({ data: { code: 1200 } });
    await w.get('.ok').trigger('click');
    await flushPromises();
    expect(vi.mocked(request.post).mock.calls[0]?.[1]).toEqual({
      tp: 'curd',
      task: { ...task, tp: 0 },
    });
    expect(task.tp).toBe(1);
    w.vm.open();
    await flushPromises();
    expect(w.get('input').element.value).toBe('');
    expect(w.findAllComponents(Select)[1].props('value')).toBeUndefined();
  });
  it('changes available operations with the engine and drops a late database response', async () => {
    const w = mount(Editor, { global, props: { operations } });
    w.vm.open(task);
    await flushPromises();
    let finish!: (v: ReturnType<typeof ok>) => void;
    vi.mocked(request.get)
      .mockReturnValueOnce(
        new Promise((r) => {
          finish = r;
        }),
      )
      .mockResolvedValueOnce(ok(['db0']));
    const [, source, db, table, type] = w.findAllComponents(Select);
    const options = () => JSON.stringify(type.props('options'));
    expect(options()).toContain('REPLACE');
    expect(options()).not.toContain('MERGE');
    source.vm.$emit('change', 'pg');
    await flushPromises();
    expect(options()).toContain('MERGE');
    expect(options()).not.toContain('REPLACE');
    type.vm.$emit('update:value', 6);
    await flushPromises();
    source.vm.$emit('change', 'redis');
    await flushPromises();
    finish(ok(['old']));
    await flushPromises();
    expect(db.props('options')).toEqual([{ value: 'db0', label: 'db0' }]);
    expect(options()).toContain('SET');
    expect(options()).not.toContain('MERGE');
    for (const field of [db, table, type])
      expect(field.props('value')).toBeUndefined();
  });
});
