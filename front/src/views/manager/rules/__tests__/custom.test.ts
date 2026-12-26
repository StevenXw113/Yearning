import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd, { App } from 'ant-design-vue';
import i18n from '@/lang';
import {
  getRuleSets,
  getRuleCatalog,
  addRules,
  deleteRules,
  getRuleHistory,
  rollbackRule,
  getCustomRuleList,
  type RuleSet,
  type RuleManifest,
  importRuleSet,
  updateRules,
  exportRuleSet,
  type RuleSetDefinition,
} from '@/apis/rules';
import Custom from '../custom.vue';
import Index from '../index.vue';
import TextRules from '../TextRules.vue';

const envelope: {
  dialect: string;
  scope: string;
  definition: RuleSetDefinition;
} = {
  dialect: 'hbase',
  scope: 'data_source',
  definition: {
    dialect: 'hbase',
    scope: 'data_source',
    settings: {},
    rules: [
      { id: 'HBaseForceMask', enabled: true, level: 'error' },
      {
        id: 'HBaseMaxScanRows',
        enabled: false,
        level: 'observe',
      },
    ],
  },
};
vi.mock(import('@/apis/rules'), async (original) => ({
  ...(await original()),
  getRuleCatalog: vi.fn(),
  addRules: vi.fn(),
  deleteRules: vi.fn().mockResolvedValue({ data: { code: 1200 } }),
  getRuleHistory: vi.fn().mockResolvedValue({
    data: {
      code: 1200,
      payload: [
        { id: 42, rule_id: 7, note: 'test', can_rollback: true },
        { id: 43, rule_id: 7, note: 'created', can_rollback: false },
      ],
    },
  }),
  rollbackRule: vi.fn(),
  getRuleSets: vi.fn(),
  getCustomRuleList: vi
    .fn()
    .mockResolvedValue({ data: { code: 1200, payload: [] } }),
  updateRules: vi.fn().mockResolvedValue({ data: { code: 1200 } }),
  exportRuleSet: vi.fn(),
  importRuleSet: vi.fn().mockResolvedValue({ data: { code: 1201 } }),
}));

const defaultRule = {
  id: 7,
  version: 3,
  default_key: 'hbase',
  desc: 'Built in',
  ...envelope,
  ref_count: 1,
  ref_sources: ['warehouse'],
};
const customRule = { id: 8, version: 2, desc: 'read', ...envelope };
const catalog: RuleManifest[] = [
  'MySQL',
  'PostgreSQL',
  'MongoDB',
  'Redis',
  'Doris',
  'HBase',
  'Future',
].map((name, db_type) => ({
  name,
  db_type,
  dialect: [
    'mysql',
    'postgres',
    'mongodb',
    'redis',
    'doris',
    'hbase',
    'future',
  ][db_type],
  scope: 'data_source',
  rules:
    name === 'HBase'
      ? ['HBaseForceMask', 'HBaseMaxScanRows', 'HBaseAllowPut'].map((id) => ({
          id,
          name: id,
          effect:
            id === 'HBaseAllowPut'
              ? ('permission' as const)
              : ('constraint' as const),
          desc: '',
          category: 'security',
          modes: ['query'],
          param_type: 'none' as const,
          default_level: 'error' as const,
          allowed_levels:
            id === 'HBaseForceMask'
              ? ['error' as const]
              : ['error' as const, 'observe' as const],
          safety_baseline: false,
          production_recommended: false,
        }))
      : [
          {
            id: name + '.extension',
            name: name + ' dynamic',
            desc: '',
            category: 'query',
            modes: ['query'],
            param_type: 'none',
            default_level: 'warn',
            production_recommended: false,
            safety_baseline: false,
          },
        ],
}));
const records = [
  customRule,
  defaultRule,
  ...catalog
    .filter((m) => m.dialect !== 'hbase')
    .map(({ dialect, db_type, rules }) => ({
      id: db_type + 11,
      version: 1,
      dialect,
      scope: 'data_source',
      desc: dialect,
      default_key: dialect,
      definition: {
        dialect,
        scope: 'data_source',
        settings: { max_affect_rows: 123 },
        rules: [{ id: rules[0].id, enabled: true, level: 'warn' as const }],
      },
    })),
];
const response = <T>(payload: T) => ({
  data: { code: 1200, text: '', payload },
});
function list(items: RuleSet[]) {
  vi.mocked(getRuleSets, { partial: true }).mockResolvedValue(response(items));
}
const confirm = vi.fn((options: { onOk: () => void; onCancel: () => void }) =>
  options.onOk(),
);
enableAutoUnmount(afterEach);
afterEach(() => {
  vi.restoreAllMocks();
});
beforeEach(() => {
  vi.clearAllMocks();
  vi.spyOn(App, 'useApp').mockReturnValue({
    modal: { confirm },
    message: { success: vi.fn(), warning: vi.fn(), error: vi.fn() },
  } as unknown as ReturnType<typeof App.useApp>);
  list(records);
  vi.mocked(rollbackRule, { partial: true }).mockResolvedValue(
    response(defaultRule),
  );
  vi.mocked(getRuleCatalog, { partial: true }).mockResolvedValue(
    response(catalog),
  );
});
async function page(dialect = 'hbase') {
  const wrapper = mount(Custom, {
    props: { manifest: catalog.find((item) => item.dialect === dialect)! },
    global: {
      plugins: [Antd, i18n],
      stubs: {
        APopconfirm: {
          name: 'APopconfirm',
          emits: ['confirm'],
          template: '<div><slot/></div>',
        },
        ADrawer: {
          props: ['open'],
          template: '<div v-if="open"><slot/></div>',
        },
        AModal: {
          name: 'AModal',
          props: ['open', 'title'],
          emits: ['ok'],
          template: '<div v-if="open"><slot/></div>',
        },
      },
    },
  });
  await flushPromises();
  const click = async (key: string) => {
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (b) =>
          b.text().replace(/\s/g, '') === i18n.global.t(key).replace(/\s/g, ''),
      )!
      .trigger('click');
    await flushPromises();
  };
  const modal = () =>
    wrapper.findAllComponents({ name: 'AModal' }).find((m) => m.props('open'))!;
  const select = () => wrapper.getComponent({ name: 'ASelect' });
  const choose = async (id: number) => {
    await select().vm.$emit('update:value', id);
    await flushPromises();
  };
  return { wrapper, click, modal, select, choose };
}

it('仅原始 Definition 原文提交、保留重复键，目标为当前方言', async () => {
  const { click, modal } = await page();
  await click('ruleSetImport');
  await modal()
    .getComponent({ name: 'AInput' })
    .vm.$emit('update:value', 'copy');
  for (const raw of [
    JSON.stringify(envelope),
    JSON.stringify({ ...envelope.definition, dialect: 'redis' }),
  ]) {
    await modal().getComponent({ name: 'AUpload' }).props('beforeUpload')({
      name: 'bad.json',
      text: async () => raw,
    });
    await modal().vm.$emit('ok');
    expect(importRuleSet).not.toHaveBeenCalled();
  }
  for (const text of [
    JSON.stringify(envelope.definition),

    '  {"dialect":"hbase","scope":"data_source","settings":{},"rules":[],"rules":[]}\n',
  ]) {
    await modal().getComponent({ name: 'AUpload' }).props('beforeUpload')({
      name: 'rules.json',
      text: async () => text,
    });
    await modal().vm.$emit('ok');
    await flushPromises();
    expect(importRuleSet).toHaveBeenLastCalledWith('copy', text, 'hbase');
  }
});

it('默认集和同方言自定义集隔离，保存导出不携带列表元数据', async () => {
  const { wrapper, click, choose, select } = await page();
  expect(select().props('value')).toBe(7);
  expect(
    select()
      .props('options')
      .map((item: { value: number }) => item.value),
  ).toEqual([7, 8]);
  expect(wrapper.text()).toContain('warehouse');
  expect(wrapper.text()).toContain('强制结果脱敏');
  expect(wrapper.text()).toContain('危险操作');
  expect(wrapper.findComponent({ name: 'APopconfirm' }).exists()).toBe(false);
  await choose(8);
  expect(wrapper.text()).not.toContain('warehouse');
  expect(wrapper.text()).toContain('强制结果脱敏');
  await click('common.save');
  expect(updateRules).not.toHaveBeenCalled();
  await wrapper.get('[data-testid=rule-set-name]').setValue('read only');
  await click('common.save');
  expect(updateRules).toHaveBeenCalledWith({
    id: 8,
    version: 2,
    desc: 'read only',
    ...envelope,
  });
  const download = vi
    .spyOn(HTMLAnchorElement.prototype, 'click')
    .mockImplementation(() => undefined);
  const blob = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:rules');
  vi.mocked(exportRuleSet, { partial: true }).mockResolvedValue({
    data: {
      code: 1200,
      text: '',
      payload: envelope.definition,
    },
  });
  try {
    await click('ruleSetExport');
    expect(exportRuleSet).toHaveBeenCalledWith(8);
    expect(download).toHaveBeenCalled();
    expect(JSON.parse(await (blob.mock.lastCall![0] as Blob).text())).toEqual(
      envelope.definition,
    );
  } finally {
    download.mockRestore();
    blob.mockRestore();
  }
});

it('复制默认集为独立自定义，按新 ID 选中，更新后读取新版本，再删除回默认', async () => {
  const { wrapper, click, select } = await page();
  await click('ruleSetCopy');
  const name = () =>
    wrapper
      .findAllComponents({ name: 'AInput' })
      .find((item) => item.attributes('data-testid') === 'rule-set-name')!;
  await name().vm.$emit('update:value', ' new rule ');
  const created = { ...customRule, id: 23, version: 1, desc: 'new rule' };
  vi.mocked(addRules, { partial: true }).mockResolvedValue(response(created));
  list([...records, created]);
  await click('common.save');
  expect(addRules).toHaveBeenCalledWith({ ...envelope, desc: 'new rule' });
  expect(select().props('value')).toBe(23);
  await name().vm.$emit('update:value', 'renamed');
  list([...records, { ...created, desc: 'renamed', version: 2 }]);
  await click('common.save');
  expect(updateRules).toHaveBeenCalledWith({ ...created, desc: 'renamed' });
  expect(name().props('value')).toBe('renamed');
  list(records);
  await wrapper.getComponent({ name: 'APopconfirm' }).vm.$emit('confirm');
  await flushPromises();
  expect(deleteRules).toHaveBeenCalledWith({ id: 23, version: 2 });
  expect(select().props('value')).toBe(7);
});

it('默认集历史使用实际 ID，按历史 ID 和当前版本回滚后刷新', async () => {
  const { wrapper, click } = await page();
  await click('ruleHistory');
  expect(getRuleHistory).toHaveBeenCalledWith(7);
  expect(wrapper.findAllComponents({ name: 'APopconfirm' })).toHaveLength(1);
  expect(wrapper.text()).toContain('created');
  list([{ ...defaultRule, version: 5 }]);
  await wrapper.getComponent({ name: 'APopconfirm' }).vm.$emit('confirm');
  await flushPromises();
  expect(rollbackRule).toHaveBeenCalledWith({ id: 42, version: 3 });
  await wrapper
    .get('[data-rule-id=HBaseForceMask]')
    .getComponent({ name: 'ASwitch' })
    .vm.$emit('update:checked', false);
  await click('common.save');
  expect(updateRules).toHaveBeenCalledWith({
    ...envelope,
    definition: {
      ...envelope.definition,
      rules: [
        { ...envelope.definition.rules[0], enabled: false },
        envelope.definition.rules[1],
      ],
    },
    desc: 'Built in',
    id: 7,
    version: 5,
  });
});

it('Mongo 页签导入使用 mongodb，刷新后自动定位新自定义集', async () => {
  const { select, click, modal } = await page('mongodb');
  await click('ruleSetImport');
  await modal()
    .getComponent({ name: 'AInput' })
    .vm.$emit('update:value', 'imported');
  const raw =
    ' {"dialect":"mongodb","scope":"data_source","settings":{},"rules":[]} ';
  await modal().getComponent({ name: 'AUpload' }).props('beforeUpload')({
    name: 'r.json',
    text: async () => raw,
  });
  const imported = {
    ...records.find((item) => item.dialect === 'mongodb')!,
    id: 29,
    version: 1,
    default_key: '',
    desc: 'imported',
  };
  vi.mocked(importRuleSet, { partial: true }).mockResolvedValueOnce(
    response(imported),
  );
  list([...records, imported]);
  await modal().vm.$emit('ok');
  await flushPromises();
  expect(importRuleSet).toHaveBeenCalledWith('imported', raw, 'mongodb');
  expect(select().props('value')).toBe(29);
});

it('六个一级类型页签直接打开类型默认，另保留文本规则', async () => {
  const wrapper = mount(Index, {
    global: { plugins: [Antd, i18n], stubs: { PageHeader: true } },
  });
  await flushPromises();
  const tabs = wrapper.findAll('[role="tab"]');
  expect(tabs.map((tab) => tab.text())).toEqual([
    'MySQL',
    'PostgreSQL',
    'MongoDB',
    'Redis',
    'Doris',
    'HBase',
    'Future',
    '文本规则',
  ]);
  expect(wrapper.getComponent({ name: 'ASelect' }).props('value')).toBe(11);
  await tabs[5].trigger('click');
  await flushPromises();
  expect(wrapper.text()).toContain('强制结果脱敏');
  await tabs[6].trigger('click');
  await flushPromises();
  expect(wrapper.text()).toContain('Future dynamic');
  expect(getRuleCatalog).toHaveBeenCalledTimes(1);
  await tabs[7].trigger('click');
  await flushPromises();
  expect(getCustomRuleList).toHaveBeenCalled();
  expect(wrapper.text()).toContain('新增规则');
});

it.each(['mysql', 'postgres', 'mongodb', 'redis', 'doris', 'future'])(
  '%s 仅按清单编辑与保存，保留设置和版本，不复制引用信息',
  async (dialect) => {
    const { wrapper, click } = await page(dialect);
    const record = records.find((item) => item.dialect === dialect)!;
    expect(wrapper.findAll('[data-rule-id]')).toHaveLength(1);
    expect(wrapper.text()).not.toContain('危险操作');
    expect(wrapper.find('[data-testid="rule-set-name"]').exists()).toBe(false);
    const { id, version, desc, scope, definition } = record;
    await wrapper
      .getComponent({ name: 'ASwitch' })
      .vm.$emit('update:checked', false);
    await click('common.save');
    expect(updateRules).toHaveBeenCalledWith({
      id,
      version,
      desc,
      scope,
      definition: {
        ...definition,
        rules: [{ ...definition.rules[0], enabled: false }],
      },
      dialect,
    });
  },
);

it('被引用的自定义集提示解除绑定，禁止删除；切换规则集不会污染原始配置', async () => {
  list([
    defaultRule,
    { ...customRule, ref_count: 1, ref_sources: ['analytics'] },
  ]);
  const { wrapper, choose } = await page();
  await choose(8);
  expect(wrapper.text()).toContain('analytics');
  expect(wrapper.text()).toContain('解除所有数据源引用');
  await wrapper.getComponent({ name: 'APopconfirm' }).vm.$emit('confirm');
  expect(deleteRules).not.toHaveBeenCalled();
  const mask = () =>
    wrapper
      .get('[data-rule-id="HBaseForceMask"]')
      .getComponent({ name: 'ASwitch' });
  await mask().vm.$emit('update:checked', false);
  confirm.mockImplementationOnce((options) => options.onCancel());
  await choose(7);
  expect(confirm).toHaveBeenCalledOnce();
  expect(mask().props('checked')).toBe(false);
  await choose(7);
  expect(mask().props('checked')).toBe(true);
  await choose(8);
  expect(mask().props('checked')).toBe(true);
});

it('跨页签保留未保存修改；查看差异、逐项撤销后可直接切换', async () => {
  const w = mount(Index, {
    global: {
      plugins: [Antd, i18n],
      stubs: {
        PageHeader: true,
        ADrawer: {
          props: ['open'],
          template: '<div v-if="open"><slot/></div>',
        },
      },
    },
  });
  await flushPromises();
  const tabs = w.findAll('[role=tab]');
  await w.getComponent({ name: 'ASwitch' }).vm.$emit('update:checked', false);
  const unload = new Event('beforeunload', { cancelable: true });
  window.dispatchEvent(unload);
  expect(unload.defaultPrevented).toBe(true);
  confirm.mockImplementationOnce((options) => options.onCancel());
  await tabs[1].trigger('click');
  await flushPromises();
  expect(w.text()).toContain('MySQL dynamic');
  await w.get('[data-testid=review]').trigger('click');
  const diff = w.get('.comparison');
  expect(diff.text()).toContain('修改前 已启用');
  expect(diff.text()).toContain('修改后 未启用');
  await w.get('.change-title button').trigger('click');
  expect(w.find('[data-testid=review]').exists()).toBe(false);
  expect(w.getComponent({ name: 'ASwitch' }).props('checked')).toBe(true);
  await tabs[1].trigger('click');
  await flushPromises();
  expect(w.text()).toContain('PostgreSQL dynamic');
  expect(confirm).toHaveBeenCalledOnce();
});
it('更新失败后保留草稿与修改摘要', async () => {
  const { wrapper, click } = await page();
  const row = wrapper.get('[data-rule-id=HBaseForceMask]');
  await row.getComponent({ name: 'ASwitch' }).vm.$emit('update:checked', false);
  vi.mocked(updateRules).mockResolvedValueOnce({
    data: { code: 1201 },
  } as Awaited<ReturnType<typeof updateRules>>);
  await click('common.save');
  expect(wrapper.find('[data-testid=review]').exists()).toBe(true);
  expect(row.getComponent({ name: 'ASwitch' }).props('checked')).toBe(false);
});

it('文本规则加载失败可重试，支持按表达式、描述检索与清空', async () => {
  vi.mocked(getCustomRuleList, { partial: true })
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce(
      response([
        {
          id: 4,
          name: 'DDL',
          pattern: 'DROP',
          desc: '结构变更',
          enabled: 1,
          level: 'error',
        },
      ]),
    );
  const w = mount(TextRules, { global: { plugins: [Antd, i18n] } });
  await flushPromises();
  await w.get('.ant-alert button').trigger('click');
  await flushPromises();
  const input = w.get('.text-search input');
  for (const term of ['结构变更', 'drop']) {
    await input.setValue(term);
    expect(w.text()).toContain('匹配 1 / 1');
  }
  await input.setValue('missing');
  expect(w.text()).toContain('匹配 0 / 1');
  await w.get('.ant-empty button').trigger('click');
  expect(w.text()).toContain('DROP');
});
