/* eslint-disable vue/one-component-per-file -- Keep the editor and table test doubles with their regression tests. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import { defineComponent, h, ref, type PropType } from 'vue';
import Antd, { App } from 'ant-design-vue';
import i18n from '@/lang';
import Batch from '../batch.vue';
import { getEngines } from '@/apis/engines';
import { querySourceList, querySchemaList } from '@/apis/source';
import {
  userPostBatchOrder,
  getBatchOrders,
  executeBatchOrder,
  checkSQLS,
} from '@/apis/orderPostApis';

vi.mock('vue-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-router')>()),
  useRoute: () => ({ query: {} }),
}));
vi.mock('@/apis/engines', () => ({ getEngines: vi.fn() }));
vi.mock('@/apis/source', () => ({
  querySourceList: vi.fn(),
  querySchemaList: vi.fn(),
}));
vi.mock('@/apis/orderPostApis', () => ({
  userPostBatchOrder: vi.fn(),
  getBatchOrders: vi.fn(),
  executeBatchOrder: vi.fn(),
  checkSQLS: vi.fn(),
}));
vi.mock('@/components/objectInspector/objectInspector.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/objectInspector/executionPlan.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/editor/editor.vue', () => ({
  default: defineComponent({
    name: 'Editor',
    setup(_, { expose, emit }) {
      const value = ref('');
      expose({
        GetValue: () => value.value,
        ChangeEditorText: (text: string) => {
          value.value = text;
        },
      });
      return () =>
        h('textarea', {
          class: 'test-editor',
          value: value.value,
          onInput: (e: Event) => {
            value.value = (e.target as HTMLTextAreaElement).value;
          },
          onChange: () => emit('get-values', value.value),
        });
    },
  }),
}));

const feedback = { error: vi.fn(), success: vi.fn() };
const reply = (payload: unknown, code = 1200, text = '') =>
  ({ data: { code, text, payload } }) as any;
const order = {
  work_id: '123-1',
  source: 'Test source',
  data_base: 'test',
  status: 5,
};
const table = defineComponent({
  props: {
    tblRef: {
      type: Object as PropType<{ data: (typeof order)[] }>,
      required: true,
    },
  },
  setup(props, { slots }) {
    return () =>
      h(
        'div',
        { class: 'test-table' },
        props.tblRef.data.map((record) =>
          slots.bodyCell?.({ column: { key: 'status' }, record }),
        ),
      );
  },
});
function render() {
  return mount(Batch, {
    global: {
      plugins: [Antd, i18n],
      stubs: { PageHeader: true, CTable: table },
    },
  });
}
type Wrapper = ReturnType<typeof render>;
const button = (w: Wrapper, text: string) =>
  w.findAll('button').find((b) => b.text() === text)!;
async function fill(w: Wrapper, sql = 'UPDATE test SET v=1 WHERE id=1;') {
  const selects = w.findAllComponents({ name: 'ASelect' });
  selects[0].vm.$emit('update:value', 'source');
  selects[0].vm.$emit('change', 'source');
  await flushPromises();
  selects[1].vm.$emit('update:value', 'test');
  await w.find('.test-editor').setValue(sql);
  await flushPromises();
}
enableAutoUnmount(afterEach);
beforeEach(() => {
  vi.clearAllMocks();
  vi.spyOn(App, 'useApp').mockReturnValue({ message: feedback } as any);
  vi.mocked(querySourceList).mockResolvedValue(
    reply([{ source_id: 'source', source: 'Test source', db_type: 0 }]),
  );
  vi.mocked(getEngines).mockResolvedValue(
    reply([{ kind: 'mysql', db_type: 0, online_schema_change: true }]),
  );
  vi.mocked(querySchemaList).mockResolvedValue(reply(['test']));
  vi.mocked(checkSQLS).mockResolvedValue(reply([]));
  vi.mocked(userPostBatchOrder).mockResolvedValue(reply('123'));
  vi.mocked(getBatchOrders).mockResolvedValue(reply([order]));
  vi.mocked(executeBatchOrder).mockResolvedValue(
    reply([
      {
        work_id: '123-1',
        source: 'Test source',
        data_base: 'test',
        ok: false,
        msg: 'Duplicate entry',
      },
    ]),
  );
});
afterEach(() => vi.restoreAllMocks());

describe('batch work orders', () => {
  it.each([
    {
      name: '特批记录',
      records: [{ level: 1, requires_dba_approval: true }],
      blocked: false,
    },
    {
      name: '混合普通错误',
      records: [{ level: 1, requires_dba_approval: true }, { level: 1 }],
      blocked: true,
    },
  ])('$name 不改变普通错误的提交限制', async ({ records, blocked }) => {
    vi.mocked(checkSQLS).mockResolvedValue(reply(records));
    const w = render();
    await flushPromises();
    await fill(w, 'DROP TABLE test;');
    expect(checkSQLS).toHaveBeenCalled();
    await flushPromises();
    expect(button(w, '提交项目工单').attributes('disabled') !== undefined).toBe(
      blocked,
    );
  });
  it('requires a source and target database', async () => {
    const w = render();
    await flushPromises();
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(userPostBatchOrder).not.toHaveBeenCalled();
    expect(feedback.error).toHaveBeenCalledWith(
      '每条明细都需要选择数据源与目标库',
    );
  });
  it('requires nonempty SQL', async () => {
    const w = render();
    await flushPromises();
    await fill(w, '  ');
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(userPostBatchOrder).not.toHaveBeenCalled();
    expect(feedback.error).toHaveBeenCalledWith('SQL 内容不能为空');
  });
  it('submits the selected source and SQL and loads the returned project', async () => {
    const w = render();
    await flushPromises();
    await fill(w);
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(userPostBatchOrder).toHaveBeenCalledWith(
      expect.objectContaining({
        type: 1,
        delay: 'none',
        items: [
          expect.objectContaining({
            source_id: 'source',
            data_base: 'test',
            sql: 'UPDATE test SET v=1 WHERE id=1;',
          }),
        ],
      }),
    );
    expect(getBatchOrders).toHaveBeenCalledWith('123');
    expect(w.find('.test-table').text()).toContain('等待执行');
  });
  it('submits explicit gh-ost selection and resets it when changing order type', async () => {
    const w = render();
    await flushPromises();
    const kind = w.findAllComponents({ name: 'ARadioGroup' })[0];
    kind.vm.$emit('update:value', 0);
    await flushPromises();
    await fill(w, 'ALTER TABLE test ADD COLUMN extra INT;');
    const methods = w.findAllComponents({ name: 'ASelect' });
    expect(methods).toHaveLength(3);
    expect(methods[2].props('value')).toBe('native');
    methods[2].vm.$emit('update:value', 'gh-ost');
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(userPostBatchOrder).toHaveBeenLastCalledWith(
      expect.objectContaining({
        type: 0,
        items: [expect.objectContaining({ ddl_method: 'gh-ost' })],
      }),
    );
    kind.vm.$emit('update:value', 1);
    await flushPromises();
    await fill(w);
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(w.findAllComponents({ name: 'ASelect' })).toHaveLength(2);
    expect(userPostBatchOrder).toHaveBeenLastCalledWith(
      expect.objectContaining({
        type: 1,
        items: [expect.objectContaining({ ddl_method: 'native' })],
      }),
    );
  });
  it('does not report rejected submissions as successful', async () => {
    vi.mocked(userPostBatchOrder).mockResolvedValue(
      reply(null, 5555, '第 2 条明细无权限'),
    );
    const w = render();
    await flushPromises();
    await fill(w);
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(feedback.success).not.toHaveBeenCalled();
    expect(feedback.error).toHaveBeenCalledWith('第 2 条明细无权限');
    expect(getBatchOrders).not.toHaveBeenCalled();
  });
  it('preserves execution errors after refreshing the child statuses', async () => {
    const w = render();
    await flushPromises();
    await fill(w);
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    w.findComponent({ name: 'APopconfirm' }).vm.$emit('confirm');
    await flushPromises();
    expect(executeBatchOrder).toHaveBeenCalledWith('123');
    expect(getBatchOrders).toHaveBeenCalledTimes(2);
    expect(w.text()).toContain('Duplicate entry');
  });
  it('shows a rejected batch execution without rendering an invalid result payload', async () => {
    const w = render();
    await flushPromises();
    await fill(w);
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    vi.mocked(executeBatchOrder).mockResolvedValue(
      reply(null, 5555, '无权执行该批次'),
    );
    w.findComponent({ name: 'APopconfirm' }).vm.$emit('confirm');
    await flushPromises();
    expect(feedback.error).toHaveBeenCalledWith('无权执行该批次');
    expect(getBatchOrders).toHaveBeenCalledTimes(1);
  });
  it('renders status 3 as executing', async () => {
    vi.mocked(getBatchOrders).mockResolvedValue(
      reply([{ ...order, status: 3 }]),
    );
    const w = render();
    await flushPromises();
    await fill(w);
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(w.find('.test-table').text()).toContain('执行中');
  });
});
