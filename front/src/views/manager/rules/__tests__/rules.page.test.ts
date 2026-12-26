import { afterEach, expect, it } from 'vitest';
import { enableAutoUnmount, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import type { RuleManifest, RuleSetRule } from '@/apis/rules';
import ManifestEditor from '../ManifestEditor.vue';

enableAutoUnmount(afterEach);
afterEach(() => {
  i18n.global.locale.value = 'zh_CN';
});
function editor(count: number) {
  const manifest: RuleManifest = {
    db_type: 37,
    dialect: 'future',
    name: 'Future',
    scope: 'data_source',
    rules: Array.from({ length: count }, (_, i) => ({
      id: 'future.' + i,
      name: 'Rule ' + i,
      desc: 'Check ' + i,
      category: i === 0 ? 'query' : 'extension',
      modes: [i === 0 ? 'query' : 'write'],
      param_type: 'none',
      default_level: 'warn',
      allowed_levels: ['warn', 'error'],
      production_recommended: i === 0,
      safety_baseline: i === 0,
    })),
  };
  const wrapper = mount(ManifestEditor, {
    props: {
      manifest,
      'modelValue': [] as RuleSetRule[],
      'onUpdate:modelValue': (rules: RuleSetRule[]) => {
        void wrapper.setProps({ modelValue: rules });
      },
    },
    global: { plugins: [Antd, i18n] },
  });
  return wrapper;
}

it('分类显示条数，可折叠、重新展开，隐藏规则的本地修改不丢失', async () => {
  const w = editor(3);
  const head = w.get('[data-group="extension"]');
  expect(head.text()).toContain('2');
  const row = () => w.get('[data-rule-id="future.1"]');
  await row()
    .getComponent({ name: 'ASwitch' })
    .vm.$emit('update:checked', true);
  await head.trigger('click');
  expect(w.findAll('[data-rule-id]')).toHaveLength(1);
  await head.trigger('click');
  expect(row().getComponent({ name: 'ASwitch' }).props('checked')).toBe(true);
});

it('大目录延迟挂载折叠组控件，搜索扫描全部组，模式可与关键字叠加', async () => {
  const w = editor(85);
  expect(w.findAll('[data-rule-id]')).toHaveLength(1);
  await w
    .getComponent<import('vue').ComponentPublicInstance>('.rule-search')
    .vm.$emit('update:value', 'future.84');
  expect(w.text()).toContain('Rule 84');
  await w
    .getComponent<import('vue').ComponentPublicInstance>(
      '[data-testid="manifest-mode"]',
    )
    .vm.$emit('update:value', 'query');
  expect(w.findAll('[data-rule-id]')).toHaveLength(0);
  await w
    .getComponent<import('vue').ComponentPublicInstance>('.rule-search')
    .vm.$emit('update:value', '');
  expect(w.text()).toContain('Rule 0');
  expect(w.text()).toContain('安全基线');
  i18n.global.locale.value = 'en_US';
  await w.vm.$nextTick();
  expect(w.text()).toContain('Safety baseline');
  expect(w.text()).toContain('Queries');
});

it('英文环境按目录 ID 本地化规则、操作和分类，未翻译项回退到目录文本', async () => {
  i18n.global.locale.value = 'en_US';
  const manifest: RuleManifest = {
    dialect: 'postgres',
    db_type: 1,
    name: 'PostgreSQL',
    scope: 'data_source',
    rules: [
      {
        id: 'PostgresSelectStar',
        name: '通配字段查询检查',
        desc: '检查通配符',
        category: 'query',
        modes: ['query'],
        effect: 'finding',
        param_type: 'none',
        default_level: 'warn',
        safety_baseline: false,
        production_recommended: false,
      },
    ],
  };
  const w = mount(ManifestEditor, {
    props: { manifest, modelValue: [] },
    global: { plugins: [Antd, i18n] },
  });
  expect(w.text()).toContain('Wildcard projection');
  expect(w.text()).toContain('COUNT(*)');
  expect(w.text()).toContain('Enable check');
  expect(w.text()).not.toContain('通配字段');
});

it('撤回开关后不把原本缺省的规则写入定义，数量按筛选结果更新', async () => {
  const w = editor(3);
  const toggle = w
    .get('[data-rule-id="future.1"]')
    .getComponent({ name: 'ASwitch' });
  await toggle.vm.$emit('update:checked', true);
  expect(w.get('.results').text()).toContain('已启用 1 条');
  await toggle.vm.$emit('update:checked', false);
  expect(w.props('modelValue')).toEqual([]);
  expect(w.get('.results').text()).toContain('已启用 0 条');
  await w.get('.rule-search input').setValue('future.2');
  const category = w
    .findAllComponents({ name: 'ASelect' })
    .find((item) => item.attributes('data-testid') === 'manifest-category');
  expect(category?.props('options')).toContainEqual({
    value: 'extension',
    label: 'extension (1)',
  });
});

it('规则编号只参与检索，说明独立成列，操作区不再提供备注', async () => {
  const w = editor(3);
  await w.get('.rule-search input').setValue('future.2');
  expect(w.findAll('[data-rule-id]')).toHaveLength(1);
  const row = w.get('[data-rule-id="future.2"]');
  expect(row.text()).not.toContain('future.2');
  expect(row.get('.identity strong').text()).toBe('Rule 2');
  expect(row.get('.info .description').text()).toBe('Check 2');
  expect(row.find('textarea').exists()).toBe(false);
  expect(row.text()).not.toContain('备注');
  await row.getComponent({ name: 'ASwitch' }).vm.$emit('update:checked', true);
  expect(w.props('modelValue')).toEqual([
    { id: 'future.2', enabled: true, level: 'warn' },
  ]);
});
