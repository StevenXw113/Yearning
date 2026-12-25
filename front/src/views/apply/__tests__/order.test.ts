import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import { defineComponent, h, ref } from 'vue';
import { createPinia } from 'pinia';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import router from '@/router';
import { takeSplitDraft } from '@/lib/changeTools';
import Order from '../order.vue';
import { queryTimeline } from '@/apis/source';
import { reviewChange, userPostOrder } from '@/apis/orderPostApis';

vi.mock('vue-router', async (original) => ({
  ...(await original<typeof import('vue-router')>()),
  useRoute: () => ({
    query: {
      type: '0',
      source_id: 'source',
      source: 'sample',
      db_type: '0',
      idc: 'test',
    },
  }),
  onBeforeRouteLeave: vi.fn(),
}));
vi.mock('@/router', () => ({ default: { replace: vi.fn(), push: vi.fn() } }));
vi.mock('@/apis/engines', () => ({
  getEngines: async () => ({
    data: {
      payload: [
        {
          kind: 'mysql',
          name: 'MySQL',
          language: 'sql',
          db_type: 0,
          online_schema_change: true,
        },
      ],
    },
  }),
}));
vi.mock('@/apis/source', () => ({
  querySchemaList: async () => ({ data: { code: 1200, payload: ['test'] } }),
  queryTimeline: vi.fn(),
}));
vi.mock('@/apis/orderPostApis', () => ({
  reviewChange: vi.fn(),
  userPostOrder: vi.fn(),
}));
vi.mock('@/components/editor/impl', () => ({
  useSqlCompletion: () => ({
    register: vi.fn(),
    dispose: vi.fn(),
    nonFields: ref([]),
  }),
}));
vi.mock('@/components/objectInspector/executionPlan.vue', () => ({
  default: { methods: { clear: vi.fn() }, template: '<div />' },
}));
vi.mock('@/components/objectInspector/objectInspector.vue', () => ({
  default: { template: '<div />' },
}));
vi.mock('@/components/editor/editor.vue', () => ({
  default: defineComponent({
    setup(_, { expose, emit }) {
      let value = '';
      expose({ GetValue: () => value });
      return () =>
        h('textarea', {
          class: 'test-command',
          onInput: (e: Event) => {
            value = (e.target as HTMLTextAreaElement).value;
            emit('change-content');
          },
          onChange: () => emit('get-values', 'selected fragment'),
        });
    },
  }),
}));
const reply = (type: number) =>
  ({
    data: {
      code: 1200,
      payload: {
        change: {
          type,
          change_category: type ? 'DATA' : 'SCHEMA',
          change_operation: type ? 'UPDATE' : 'ALTER TABLE',
        },
        records: [{ level: 2 }],
      },
    },
  }) as any;
const render = async () => {
  const w = mount(Order, {
    global: {
      plugins: [createPinia(), Antd, i18n],
      stubs: { PageHeader: true, AuditResults: true },
    },
  });
  await flushPromises();
  const db = w.findComponent({ name: 'ASelect' });
  db.vm.$emit('update:value', 'test');
  db.vm.$emit('change', 'test');
  await w.find('textarea:not(.test-command)').setValue('test order');
  return {
    w,
    db,
    command: w.find('.test-command'),
    submit: w.find('.order-settings button.ant-btn-primary'),
  };
};
enableAutoUnmount(afterEach);
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(userPostOrder).mockResolvedValue({ data: { code: 1200 } } as any);
  vi.mocked(queryTimeline).mockResolvedValue({
    data: {
      code: 1200,
      payload: [{ desc: 'review', auditor: ['alice'], type: 1 }],
    },
  } as any);
});

it('reviews the entire document, ignores the old route type and submits the resolved permission type', async () => {
  vi.mocked(reviewChange).mockResolvedValue(reply(1));
  const { w, command, submit } = await render();
  expect(submit.attributes('disabled')).toBeDefined();
  const sql = 'UPDATE t SET x=2 WHERE id=1';
  await command.setValue(sql);
  await flushPromises();
  expect(reviewChange).toHaveBeenCalledWith({
    source_id: 'source',
    data_base: 'test',
    sql,
  });
  expect(w.text()).toContain('数据变更');
  expect(w.text()).not.toContain('含示例数据');
  await submit.trigger('click');
  await flushPromises();
  expect(userPostOrder).toHaveBeenCalledWith(
    expect.objectContaining({ type: 1, sql, ddl_method: 'native' }),
  );
  expect(queryTimeline).toHaveBeenCalledWith('source', '');
  expect(vi.mocked(userPostOrder).mock.calls[0][0]).not.toHaveProperty('needs_dba_input');
});

it('requires actual review records even if classification succeeded', async () => {
  const result = reply(1);
  result.data.payload.records = [];
  vi.mocked(reviewChange).mockResolvedValue(result);
  const { command, submit } = await render();
  await command.setValue('UPDATE t SET x=2 WHERE id=1');
  await flushPromises();
  expect(submit.attributes('disabled')).toBeDefined();
  expect(userPostOrder).not.toHaveBeenCalled();
});

it('discards stale checks and invalidates a successful review when switching database', async () => {
  let finish!: (r: any) => void;
  vi.mocked(reviewChange)
    .mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    )
    .mockResolvedValueOnce(reply(0));
  const { w, db, command, submit } = await render();
  await command.setValue('UPDATE t SET x=2 WHERE id=1');
  await command.setValue('ALTER TABLE t ADD v int');
  await flushPromises();
  finish(reply(1));
  await flushPromises();
  expect(w.text()).toContain('ALTER TABLE');
  expect(submit.attributes('disabled')).toBeUndefined();
  db.vm.$emit('update:value', 'next');
  db.vm.$emit('change', 'next');
  await flushPromises();
  expect(w.text()).not.toContain('ALTER TABLE');
  expect(submit.attributes('disabled')).toBeDefined();
});

it.each([true, false])('always leaves production execution to operations (legacy auto: %s)', async (auto) => {
  vi.mocked(queryTimeline).mockResolvedValue({
    data: {
      code: 1200,
      payload: [
        { production: true, production_auto: auto, desc: '开发提交', auditor: [], type: 0 },
        { desc: '变更审批', auditor: ['reviewer'], type: 1 },
      ],
    },
  } as any);
  vi.mocked(reviewChange).mockResolvedValue(reply(1));
  const { w, command, submit } = await render();
  await command.setValue('UPDATE t SET x=2 WHERE id=1');
  await flushPromises();
  expect(w.text()).toContain('由系统管理员在工单上选择立即执行或定时执行');
  expect(w.find('#exec-options').exists()).toBe(false);
  await submit.trigger('click');
  await flushPromises();
  expect(userPostOrder).toHaveBeenCalledWith(
    expect.objectContaining({ delay: 'manual' }),
  );
});

it('shows test source risk', async () => {
  const r = reply(1);
  Object.assign(r.data.payload.change, {
    test_exempt: true,
    risk_level: 3,
    risk_snapshot: {
      version: 1,
      policy: { high: 1000, critical: 10000 },
      rule_id: 1,
      rules_digest: 'abcdef1234567890',
      unit: 'row',
      impact: null,
      objects: ['orders'],
      reasons: ['unknown'],
    },
  });
  vi.mocked(reviewChange).mockResolvedValue(r);
  const { w, command, submit } = await render();
  await command.setValue('UPDATE orders SET x=2 WHERE id=1');
  await flushPromises();
  expect(w.text()).toContain('高风险');
  expect(w.text()).toContain('影响范围未知');
  expect(w.text()).toContain('无需审批');
  await submit.trigger('click');
  await flushPromises();
  expect(userPostOrder).toHaveBeenCalledWith(
    expect.objectContaining({ delay: 'none' }),
  );
  expect(vi.mocked(userPostOrder).mock.calls[0][0]).not.toHaveProperty(
    'test_exempt',
  );
});

async function directForm() {
  vi.mocked(queryTimeline).mockResolvedValue({
    data: { code: 1200, payload: [] },
  } as any);
  const form = await render();
  (form.command.element as HTMLTextAreaElement).value =
    'UPDATE t SET x=1 WHERE id=1';
  await form.command.trigger('input');
  expect(form.submit.text()).toContain('提交并执行');
  expect(form.w.text()).not.toContain('人工执行');
  expect(reviewChange).not.toHaveBeenCalled();
  expect(userPostOrder).not.toHaveBeenCalled();
  return form;
}
it('checks the full change on explicit submit and only sends one execution request', async () => {
  const r = reply(1);
  r.data.payload.change.test_exempt = true;
  vi.mocked(reviewChange).mockResolvedValue(r);
  const { submit } = await directForm();
  await Promise.all([submit.trigger('click'), submit.trigger('click')]);
  await flushPromises();
  expect(reviewChange).toHaveBeenCalledTimes(1);
  expect(userPostOrder).toHaveBeenCalledTimes(1);
  expect(userPostOrder).toHaveBeenCalledWith(
    expect.objectContaining({
      type: 1,
      delay: 'none',
      sql: 'UPDATE t SET x=1 WHERE id=1',
    }),
  );
  expect(submit.attributes('disabled')).toBeDefined();
});
it.each(['blocked', 'changed', 'policy'])(
  'does not execute a %s review',
  async (reason) => {
    let finish!: (r: any) => void;
    vi.mocked(reviewChange).mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    );
    const { command, submit } = await directForm();
    await submit.trigger('click');
    await flushPromises();
    if (reason === 'changed') {
      (command.element as HTMLTextAreaElement).value =
        'UPDATE t SET x=2 WHERE id=1';
      await command.trigger('input');
    }
    const r = reply(1);
    r.data.payload.change.test_exempt = reason !== 'policy';
    if (reason === 'blocked') r.data.payload.records = [{ level: 1 }];
    finish(r);
    await flushPromises();
    expect(userPostOrder).not.toHaveBeenCalled();
  },
);

it('never submits a mixed preview and only transfers the confirmed draft once', async () => {
  const split = [
    {
      sql: 'ALTER TABLE t ADD v INT',
      type: 0,
      change_operation: 'ALTER TABLE',
    },
    { sql: 'UPDATE t SET v=1 WHERE id=1', type: 1, change_operation: 'UPDATE' },
  ];
  vi.mocked(reviewChange).mockResolvedValue({
    data: { code: 1200, payload: { split } },
  } as any);
  const { w, command, submit } = await render();
  await command.setValue(split.map((p) => p.sql).join(';'));
  await flushPromises();
  expect(submit.attributes('disabled')).toBeDefined();
  expect(router.push).not.toHaveBeenCalled();
  await w
    .findAll('button')
    .find((b) => b.text() === '确认拆分')!
    .trigger('click');
  await flushPromises();
  expect(router.push).toHaveBeenCalledWith('/apply/batch');
  expect(takeSplitDraft()).toMatchObject({
    source: 'source',
    database: 'test',
    parts: split,
  });
  expect(takeSplitDraft()).toBeUndefined();
  expect(userPostOrder).not.toHaveBeenCalled();
});

it('requires a nonblank description and keeps the full review when only the description changes', async () => {
  vi.mocked(reviewChange).mockResolvedValue(reply(1));
  const { w, command, submit } = await render();
  const reason = w.get('textarea:not(.test-command)');
  await reason.setValue('   ');
  await command.setValue('UPDATE t SET x=2 WHERE id=1');
  await flushPromises();
  expect(w.get('.next-step').text()).toContain('请填写工单说明');
  expect(submit.attributes('disabled')).toBeDefined();
  await reason.setValue('补全历史数据');
  expect(submit.attributes('disabled')).toBeUndefined();
  expect(reviewChange).toHaveBeenCalledOnce();
});

it('never submits an empty, expired or cleared schedule and only posts the confirmed minute', async () => {
  vi.mocked(reviewChange).mockResolvedValue(reply(1));
  const { w, command, submit } = await render();
  await command.setValue('UPDATE t SET x=2 WHERE id=1');
  await flushPromises();
  await w.get('input[value="schedule"]').setValue(true);
  const time = w.get('input[type="datetime-local"]');
  expect(submit.attributes('disabled')).toBeDefined();
  await time.setValue('2000-01-01T23:55');
  expect(submit.attributes('disabled')).toBeDefined();
  await time.setValue('2099-02-01T23:59');
  expect(submit.attributes('disabled')).toBeUndefined();
  await time.setValue('');
  expect(submit.attributes('disabled')).toBeDefined();
  await w.get('input[value="manual"]').setValue(true);
  await w.get('input[value="schedule"]').setValue(true);
  expect(submit.attributes('disabled')).toBeDefined();
  await w.get('input[type=datetime-local]').setValue('2099-02-02T00:10');
  await flushPromises();
  await submit.trigger('click');
  await flushPromises();
  expect(userPostOrder).toHaveBeenCalledWith(
    expect.objectContaining({ delay: '2099-02-02 00:10' }),
  );
  expect(w.get('.next-step').text()).toContain('工单已提交');
});

it('keeps the draft and allows retry when the workflow fails to load', async () => {
  vi.mocked(queryTimeline).mockRejectedValueOnce(new Error('offline'));
  vi.mocked(reviewChange).mockResolvedValue(reply(1));
  const { w, command, submit } = await render();
  await command.setValue('UPDATE t SET x=2 WHERE id=1');
  await flushPromises();
  expect(submit.attributes('disabled')).toBeDefined();
  expect(w.get('.next-step').text()).toContain('审批流程加载失败');
  await w.get('.execution button').trigger('click');
  await flushPromises();
  expect(submit.attributes('disabled')).toBeUndefined();
  expect(userPostOrder).not.toHaveBeenCalled();
});

it('distinguishes a failed review from blocking results and makes both non-submittable', async () => {
  const block = reply(1);
  block.data.payload.records = [{ level: 1 }];
  vi.mocked(reviewChange)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce(block);
  const { w, command, submit } = await render();
  await command.setValue('UPDATE t SET x=2');
  await flushPromises();
  expect(w.get('.next-step').text()).toContain('请重新检测');
  expect(submit.attributes('disabled')).toBeDefined();
  await command.trigger('change');
  await flushPromises();
  expect(w.get('.next-step').text()).toContain('阻止提交');
  expect(submit.attributes('disabled')).toBeDefined();
});
