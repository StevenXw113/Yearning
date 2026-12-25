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
  reviewChange,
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
  reviewChange: vi.fn(),
}));
vi.mock('@/components/objectInspector/objectInspector.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('@/components/objectInspector/executionPlan.vue', () => ({
  default: { methods: { clear: vi.fn() }, template: '<div />' },
}));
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
            emit('change-content');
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
      stubs: { PageHeader: true, CTable: table, AuditResults: true },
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
    reply([
      {
        source_id: 'source',
        source: 'Project source',
        db_type: 0,
        batch_allowed: true,
      },
    ]),
  );
  vi.mocked(getEngines).mockResolvedValue(
    reply([
      {
        kind: 'mysql',
        language: 'sql',
        db_type: 0,
        online_schema_change: true,
      },
    ]),
  );
  vi.mocked(querySchemaList).mockResolvedValue(reply(['test']));
  vi.mocked(reviewChange).mockImplementation(async ({ sql }) => {
    const ddl = sql.startsWith('ALTER');
    return reply({
      change: {
        type: ddl ? 0 : 1,
        change_category: ddl ? 'SCHEMA' : 'DATA',
        change_operation: ddl ? 'ALTER TABLE' : 'UPDATE',
      },
      records: [{ level: 2 }],
    });
  });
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
    { name: '没有审核结果', records: [], blocked: true },
    {
      name: '提示记录',
      records: [{ level: 2 }],
      blocked: false,
    },
    {
      name: '混合普通错误',
      records: [{ level: 2 }, { level: 1 }],
      blocked: true,
    },
  ])('$name 不改变普通错误的提交限制', async ({ records, blocked }) => {
    vi.mocked(reviewChange).mockResolvedValue(
      reply({
        change: {
          type: 0,
          change_category: 'SCHEMA',
          change_operation: 'DROP TABLE',
        },
        records,
      }),
    );
    const w = render();
    await flushPromises();
    await fill(w, 'DROP TABLE test;');
    expect(reviewChange).toHaveBeenCalled();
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
    expect(w.text()).not.toContain('含示例数据');
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(vi.mocked(reviewChange).mock.calls[0][0]).not.toHaveProperty('needs_dba_input');
    expect(vi.mocked(userPostBatchOrder).mock.calls[0][0].items[0]).not.toHaveProperty('needs_dba_input');
    expect(userPostBatchOrder).toHaveBeenCalledWith(
      expect.objectContaining({
        type: 1,
        delay: 'manual',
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
    expect(querySourceList).toHaveBeenCalledWith('change');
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
    await w.find('.test-editor').setValue('UPDATE test SET v=1 WHERE id=1;');
    await flushPromises();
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
  it('submits a mixed project without reordering its commands', async () => {
    const w = render();
    await flushPromises();
    await fill(w);
    await button(w, '+ 添加明细').trigger('click');
    const selects = w.findAllComponents({ name: 'ASelect' });
    selects[2].vm.$emit('update:value', 'source');
    selects[2].vm.$emit('change', 'source');
    await flushPromises();
    selects[3].vm.$emit('update:value', 'test');
    await w
      .findAll('.test-editor')[1]
      .setValue('ALTER TABLE test ADD COLUMN extra INT;');
    await flushPromises();
    expect(w.text()).toContain('依赖明细 1');
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(userPostBatchOrder).toHaveBeenCalledWith(
      expect.objectContaining({
        items: [
          expect.objectContaining({ type: 1 }),
          expect.objectContaining({ type: 0 }),
        ],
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
  it('offers scheduling only to operations and uses the earliest approval deadline', async () => {
    const until = Math.floor(Date.now() / 1000) + 7200;
    const approved = { ...order, production_approver: 'review', delay: 'manual', approved_until: until };
    vi.mocked(getBatchOrders).mockResolvedValue(reply([approved]));
    const w = render();
    await flushPromises();
    await fill(w);
    await button(w, '提交项目工单').trigger('click');
    await flushPromises();
    expect(w.findComponent({ name: 'OperationsExecution' }).exists()).toBe(false);
    expect(button(w, '批量执行')).toBeUndefined();
    const allowed = { ...approved, can_operate_order: true };
    vi.mocked(getBatchOrders).mockResolvedValue(reply([
      allowed, { ...allowed, work_id: '123-2', approved_until: until - 60 },
    ]));
    await w.get('.batch-lookup button').trigger('click');
    await flushPromises();
    const actions = w.getComponent({ name: 'OperationsExecution' });
    expect(actions.props('until')).toBe(until - 60);
    const at = new Date((until - 3600) * 1000).toISOString();
    actions.vm.$emit('execute', at);
    await flushPromises();
    expect(executeBatchOrder).toHaveBeenCalledWith('123', at);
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

it('hides project submission on a direct visit with only test sources', async () => {
  vi.mocked(querySourceList).mockResolvedValue(
    reply([
      {
        source_id: 'test',
        source: 'Test',
        db_type: 0,
        batch_allowed: false,
        test_exempt: true,
      },
      {
        source_id: 'strong',
        source: 'Strong',
        db_type: 0,
        batch_allowed: false,
        test_exempt: false,
      },
    ]),
  );
  const w = render();
  await flushPromises();
  expect(w.text()).not.toContain('提交项目工单');
  expect(w.text()).not.toContain('添加明细');
  expect(w.find('.test-editor').exists()).toBe(false);
  expect(userPostBatchOrder).not.toHaveBeenCalled();
});
it('only offers eligible sources when both environments are visible', async () => {
  vi.mocked(querySourceList).mockResolvedValue(
    reply([
      { source_id: 'test', source: 'Test', db_type: 0, batch_allowed: false },
      {
        source_id: 'source',
        source: 'Production',
        db_type: 0,
        batch_allowed: true,
      },
    ]),
  );
  const w = render();
  await flushPromises();
  expect(w.findComponent({ name: 'ASelect' }).props('options')).toEqual([
    expect.objectContaining({ value: 'source' }),
  ]);
  await fill(w);
  await button(w, '提交项目工单').trigger('click');
  await flushPromises();
  expect(userPostBatchOrder).toHaveBeenCalledTimes(1);
});

it('previews mixed statements in place and checks each one only after confirmation', async () => {
  const w = render();
  await flushPromises();
  const a = 'ALTER TABLE t ADD v INT',
    b = 'UPDATE t SET v=1 WHERE id=1';
  vi.mocked(reviewChange).mockResolvedValueOnce(
    reply({
      split: [
        { sql: a, change_operation: 'ALTER TABLE', type: 0 },
        { sql: b, change_operation: 'UPDATE', type: 1 },
      ],
    }),
  );
  await fill(w, `${a};${b}`);
  await flushPromises();
  expect(w.text()).toContain('拆单预览');
  expect(reviewChange).toHaveBeenCalledTimes(1);
  await button(w, '确认拆分').trigger('click');
  await flushPromises();
  expect(
    w
      .findAll('.test-editor')
      .map((e) => (e.element as HTMLTextAreaElement).value),
  ).toEqual([a, b]);
  expect(reviewChange).toHaveBeenCalledTimes(3);
  expect(userPostBatchOrder).not.toHaveBeenCalled();
  await button(w, '上移').trigger('click');
  await button(w, '提交项目工单').trigger('click');
  await flushPromises();
  expect(
    vi
      .mocked(userPostBatchOrder)
      .mock.calls[0][0].items.map((item) => item.sql),
  ).toEqual([b, a]);
});

it('preserves five engine targets, command formats and permissions in one project', async () => {
  const kinds = ['mysql', 'mongodb', 'redis', 'postgres', 'doris'];
  const types = [0, 2, 3, 1, 4];
  const commands = [
    'ALTER TABLE t ADD v INT',
    '{"insert":"t","documents":[{"v":1}]}',
    'SET t val EX 60',
    'UPDATE t SET v=1 WHERE id=1',
    'ALTER TABLE t ADD COLUMN z INT',
  ];
  vi.mocked(querySourceList).mockResolvedValue(
    reply(
      kinds.map((kind, db_type) => ({
        source_id: kind,
        source: kind,
        db_type: types[db_type],
        batch_allowed: true,
      })),
    ),
  );
  vi.mocked(getEngines).mockResolvedValue(
    reply(
      kinds.map((kind, db_type) => ({
        kind,
        name: kind,
        db_type: types[db_type],
        language: ['sql', 'json', 'redis', 'sql', 'sql'][db_type],
      })),
    ),
  );
  const w = render();
  await flushPromises();
  for (const [i, kind] of kinds.entries()) {
    if (i) await button(w, '+ 添加明细').trigger('click');
    const selects = w.findAllComponents({ name: 'ASelect' });
    selects[2 * i].vm.$emit('update:value', kind);
    selects[2 * i].vm.$emit('change', kind);
    await flushPromises();
    selects[2 * i + 1].vm.$emit('update:value', `db${i}`);
    await w.findAll('.test-editor')[i].setValue(commands[i]);
    await flushPromises();
  }
  await button(w, '检测全部').trigger('click');
  await flushPromises();
  await button(w, '提交项目工单').trigger('click');
  await flushPromises();
  const sent = vi.mocked(userPostBatchOrder).mock.calls[0][0];
  expect(sent.type).toBeUndefined();
  expect(
    sent.items.map((o) => [o.source_id, o.data_base, o.type, o.sql]),
  ).toEqual(
    kinds.map((k, i) => [k, `db${i}`, [0, 1, 1, 1, 0][i], commands[i]]),
  );
});
