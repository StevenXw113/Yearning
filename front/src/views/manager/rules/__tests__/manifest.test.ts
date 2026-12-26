import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd, { App } from 'ant-design-vue';
import i18n from '@/lang';
import {
  addRules,
  updateRules,
  type RuleManifestRule,
  type RuleManifest,
  type RuleSetRule,
} from '@/apis/rules';
import Rules from '../rules.vue';

vi.mock(import('@/apis/rules'), async (original) => ({
  ...(await original()),
  addRules: vi
    .fn()
    .mockResolvedValue({ data: { code: 1200, payload: { id: 17 } } }),
  updateRules: vi.fn().mockResolvedValue({ data: { code: 1200 } }),
}));

const meta = (
  id: string,
  patch: Partial<RuleManifestRule>,
): RuleManifestRule => ({
  id,
  name: id,
  desc: '',
  category: 'query',
  modes: ['query'],
  effect: 'constraint',
  param_type: 'none',
  default_level: 'error',
  allowed_levels: ['error'],
  production_recommended: false,
  safety_baseline: false,
  ...patch,
});
const scope = { dialect: 'hbase', scope: 'data_source' };
const catalog: RuleManifest = {
  name: 'HBase',
  db_type: 5,
  require_enabled: true,
  ...scope,
  rules: [
    meta('HBaseMaxScanCells', {
      param_type: 'int',
      param_key: 'max_cells',
      min: 1,
      max: 1000,
      unit: 'cells',
      allowed_levels: ['error', 'warn', 'observe'],
    }),
    meta('HBaseAllowPut', {
      category: 'dml',
      effect: 'permission',
      requires: ['HBaseAllowedTables', 'HBaseAllowedFamilies'],
    }),
    meta('HBaseAllowedTables', {
      category: 'security',
      effect: 'allowlist',
      param_type: 'string',
      param_key: 'tables',
      production_recommended: true,
    }),
    meta('HBaseAllowedFamilies', {
      category: 'security',
      effect: 'allowlist',
      param_type: 'string',
      param_key: 'families',
    }),
    meta('HBaseForceMask', {
      category: 'security',
      effect: 'enforcement',
      production_recommended: true,
    }),
    meta('future', {
      category: 'query',
      name: 'Catalog addition',
      effect: 'prohibition',
    }),
  ],
};
const global = { plugins: [Antd, i18n] };
enableAutoUnmount(afterEach);
afterEach(() => {
  vi.restoreAllMocks();
});
beforeEach(() => {
  vi.clearAllMocks();
  vi.spyOn(App, 'useApp').mockReturnValue({
    message: { success: vi.fn() },
  } as unknown as ReturnType<typeof App.useApp>);
});
async function editor(existing?: RuleSetRule[], isDefault = false) {
  const wrapper = mount(Rules, {
    props: {
      manifest: catalog,
      desc: 'read',
      isAdd: !existing,
      record: existing && {
        ...scope,
        id: 7,
        version: 3,
        desc: 'read',
        default_key: isDefault ? 'hbase' : '',
        definition: { ...scope, settings: {}, rules: existing },
      },
    },
    global,
  });
  await flushPromises();
  const row = (id: string) => wrapper.get(`[data-rule-id="${id}"]`);
  const toggle = async (id: string, enabled = true) =>
    row(id)
      .getComponent({ name: 'ASwitch' })
      .vm.$emit('update:checked', enabled);
  const save = async () =>
    wrapper
      .get('button.ant-btn-primary:not(.ant-input-search-button)')
      .trigger('click');
  return { wrapper, row, toggle, save };
}

it('清单决定规则、级别、单位和范围；保存只传 Definition，不物化未配置项', async () => {
  const { wrapper, row, toggle, save } = await editor();
  expect(wrapper.text()).toContain('Catalog addition');
  expect(wrapper.text()).not.toContain('HBaseRequireLimit');
  expect(
    row('HBaseForceMask').findComponent({ name: 'ASelect' }).exists(),
  ).toBe(false);
  const id = 'HBaseMaxScanCells';
  const input = row(id).getComponent({ name: 'AInputNumber' });
  expect(input.props()).toMatchObject({ min: 1, max: 1000 });
  expect(row(id).text()).toContain('单元格');
  const level = row(id).getComponent({ name: 'ASelect' });
  expect(level.props('value')).toBe('error');
  await level.vm.$emit('update:value', 'warn');
  await save();
  expect(addRules).not.toHaveBeenCalled();
  await toggle(id);
  for (const invalid of [null, 0, 1.5, 1001]) {
    await input.vm.$emit('update:value', invalid);
    await save();
    expect(addRules).not.toHaveBeenCalled();
  }
  await input.vm.$emit('update:value', 1000);
  await save();
  expect(addRules).toHaveBeenCalledWith({
    desc: 'read',
    ...scope,
    definition: {
      ...scope,
      settings: {},
      rules: [
        {
          id,
          level: 'warn',
          enabled: true,
          params: { max_cells: 1000 },
        },
      ],
    },
  });
});

it('依赖的名单须全部启用且非空；停用参数和级别原样保留', async () => {
  const original: RuleSetRule[] = [
    {
      id: 'HBaseMaxScanCells',
      enabled: true,
      level: 'observe',
      params: { max_cells: 1 },
    },
    {
      id: 'HBaseAllowedTables',
      enabled: true,
      level: 'error',
      params: { tables: 'events' },
    },
  ];
  const { row, toggle, save, wrapper } = await editor(original);
  await toggle('HBaseMaxScanCells', false);
  await toggle('HBaseAllowPut');
  expect(row('HBaseAllowPut').text()).toContain('HBaseAllowedFamilies');
  await save();
  expect(updateRules).not.toHaveBeenCalled();
  await toggle('HBaseAllowedFamilies');
  await save();
  expect(updateRules).not.toHaveBeenCalled();
  for (const value of ['cf，meta', 'cf, meta', 'cf,cf', 'cf,', '*']) {
    await row('HBaseAllowedFamilies')
      .getComponent({ name: 'AInput' })
      .vm.$emit('update:value', value);
    await save();
    expect(updateRules).not.toHaveBeenCalled();
  }
  await row('HBaseAllowedFamilies')
    .getComponent({ name: 'AInput' })
    .vm.$emit('update:value', 'cf,meta');
  await save();
  expect(updateRules).toHaveBeenCalledWith({
    desc: 'read',
    id: 7,
    version: 3,
    ...scope,
    definition: {
      ...scope,
      settings: {},
      rules: [
        { ...original[0], enabled: false },
        original[1],
        { id: 'HBaseAllowPut', enabled: true, level: 'error' },
        {
          id: 'HBaseAllowedFamilies',
          enabled: true,
          level: 'error',
          params: { families: 'cf,meta' },
        },
      ],
    },
  });
  expect(original[0].enabled).toBe(true);
  expect(wrapper.emitted('ok')).toHaveLength(1);
});

it('分类、搜索、已启用和推荐筛选取交集，隐藏项仍参与校验', async () => {
  const { wrapper, toggle, save } = await editor();
  await toggle('HBaseForceMask');
  await toggle('HBaseAllowPut');
  await wrapper
    .getComponent<import('vue').ComponentPublicInstance>(
      '[data-testid=manifest-category]',
    )
    .vm.$emit('update:value', 'security');
  const state = wrapper.getComponent<import('vue').ComponentPublicInstance>(
    '[data-testid=manifest-status]',
  );
  await wrapper
    .getComponent({ name: 'ACheckbox' })
    .vm.$emit('update:checked', true);
  expect(wrapper.findAll('[data-rule-id]')).toHaveLength(2);
  await state.vm.$emit('update:value', 'enabled');
  expect(wrapper.findAll('[data-rule-id]')).toHaveLength(1);
  await state.vm.$emit('update:value', 'disabled');
  expect(wrapper.findAll('[data-rule-id]')).toHaveLength(1);
  expect(wrapper.find('[data-rule-id="HBaseAllowedTables"]').exists()).toBe(
    true,
  );
  await state.vm.$emit('update:value', 'enabled');
  const search =
    wrapper.getComponent<import('vue').ComponentPublicInstance>('.rule-search');
  await search.vm.$emit('update:value', 'mask');
  expect(wrapper.find('[data-rule-id="HBaseForceMask"]').exists()).toBe(true);
  await search.vm.$emit('update:value', 'tables');
  expect(wrapper.findAll('[data-rule-id]')).toHaveLength(0);
  expect(wrapper.text()).toContain('匹配 0 / 6');
  await wrapper.get('.save-bar .ant-alert button').trigger('click');
  await flushPromises();
  expect(wrapper.find('[data-rule-id="HBaseAllowPut"]').exists()).toBe(true);
  await state.vm.$emit('update:value', 'changed');
  expect(wrapper.findAll('[data-rule-id]')).toHaveLength(2);
  await wrapper.get('[data-testid=clear-filters]').trigger('click');
  expect(wrapper.findAll('[data-rule-id]')).toHaveLength(6);
  await save();
  expect(addRules).not.toHaveBeenCalled();
});

it('HBase 类型默认直接显示全部清单，禁止权限开关及绕过事件，普通项仍可编辑', async () => {
  const original = [
    { id: 'HBaseForceMask', enabled: true, level: 'error' as const },
  ];
  const { wrapper, row, toggle, save } = await editor(original, true);
  expect(wrapper.findAll('[data-rule-id]')).toHaveLength(catalog.rules.length);
  expect(wrapper.text()).toContain('危险操作');
  expect(
    row('HBaseAllowPut').getComponent({ name: 'ASwitch' }).props('disabled'),
  ).toBe(true);
  await toggle('HBaseAllowPut');
  await toggle('future');
  await save();
  expect(vi.mocked(updateRules).mock.lastCall?.[0].definition?.rules).toEqual([
    ...original,
    { id: 'future', enabled: true, level: 'error' },
  ]);
});

it('新增方言通过目录声明数字设置和至少启用一项，不依赖引擎名', async () => {
  const manifest: RuleManifest = {
    ...catalog,
    dialect: 'future',
    db_type: 87,
    name: 'Future',
    settings: [{ key: 'limit', name: 'Future limit', min: 2, max: 5 }],
  };
  const w = mount(Rules, {
    props: { manifest, desc: 'future', isAdd: true },
    global,
  });
  const save = async () =>
    w
      .get('button.ant-btn-primary:not(.ant-input-search-button)')
      .trigger('click');
  expect(w.text()).toContain('Future limit');
  expect(w.text()).toContain('请至少启用');
  const input = w.getComponent({ name: 'AInputNumber' });
  expect(input.props()).toMatchObject({ min: 2, max: 5 });
  await input.vm.$emit('update:value', 3);
  await save();
  expect(addRules).not.toHaveBeenCalled();
  await w
    .get('[data-rule-id="future"]')
    .getComponent({ name: 'ASwitch' })
    .vm.$emit('update:checked', true);
  for (const value of [0, null, 1, 2.5, 6]) {
    await input.vm.$emit('update:value', value);
    await save();
    expect(addRules).not.toHaveBeenCalled();
  }
  await input.vm.$emit('update:value', 5);
  await save();
  expect(addRules).toHaveBeenCalledWith({
    desc: 'future',
    dialect: 'future',
    scope: 'data_source',
    definition: {
      dialect: 'future',
      scope: 'data_source',
      settings: { limit: 5 },
      rules: [{ id: 'future', enabled: true, level: 'error' }],
    },
  });
});

it('shows omitted inverted restrictions as active until explicitly disabled', async () => {
  const wrapper = mount(Rules, {
    props: {
      manifest: {
        ...catalog,
        dialect: 'mysql',
        require_enabled: false,
        rules: [meta('DDLEnableDropTable', { inverted: true })],
      },
      desc: 'test',
      isAdd: true,
    },
    global,
  });
  const toggle = wrapper.getComponent({ name: 'ASwitch' });
  expect(toggle.props('checked')).toBe(true);
  await toggle.vm.$emit('update:checked', false);
  await wrapper
    .get('button.ant-btn-primary:not(.ant-input-search-button)')
    .trigger('click');
  expect(addRules).toHaveBeenCalledWith(
    expect.objectContaining({
      definition: expect.objectContaining({
        rules: [
          expect.objectContaining({ id: 'DDLEnableDropTable', enabled: false }),
        ],
      }),
    }),
  );
});
