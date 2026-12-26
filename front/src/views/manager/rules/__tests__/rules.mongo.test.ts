import { expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import Antd, { App } from 'ant-design-vue';
import i18n from '@/lang';
import { updateRules, type RuleManifest } from '@/apis/rules';
import Rules from '../rules.vue';
vi.mock(import('@/apis/rules'), async (original) => ({
  ...(await original()),
  updateRules: vi.fn().mockResolvedValue({ data: { code: 1200 } }),
}));

it('MongoDB 直接按公开 ID 分别配置集合删除和重命名，保留设置和未改动项', async () => {
  const feedback = vi
    .spyOn(App, 'useApp')
    .mockReturnValue({ message: { success: vi.fn() } } as unknown as ReturnType<
      typeof App.useApp
    >);
  const target = { dialect: 'mongodb', scope: 'data_source' };
  const manifest: RuleManifest = {
    ...target,
    name: 'MongoDB',
    db_type: 82,
    settings: [
      {
        key: 'max_affect_rows',
        name: 'Fallback',
        i18n: 'MongoMaxAffectRows.name',
        min: 0,
        max: 2147483647,
      },
    ],
    rules: ['mongo.collection.drop', 'mongo.collection.rename'].map((id) => ({
      id,
      name: id,
      desc: '',
      category: 'structure',
      modes: ['write'],
      param_type: 'none',
      default_level: 'error',
      production_recommended: false,
      safety_baseline: false,
    })),
  };
  const rules = manifest.rules.map(({ id }) => ({
    id,
    level: 'error' as const,
    enabled: true,
  }));
  const record = {
    ...target,
    desc: ' fixed ',
    id: 41,
    version: 9,
    default_key: 'mongodb',
    ref_sources: ['a'],
    definition: {
      ...target,
      rules,
      settings: { max_affect_rows: 10, execution_timeout_ms: 2000 },
    },
  };
  const w = mount(Rules, {
    props: { manifest, record, desc: 'attempted rename' },
    global: { plugins: [Antd, i18n] },
  });
  expect(w.text()).toContain('变更文档数上限');
  const row = w.get('[data-rule-id="mongo.collection.drop"]');
  expect(row.text()).toContain('集合删除');
  await row.getComponent({ name: 'ASwitch' }).vm.$emit('update:checked', false);
  await w.getComponent({ name: 'AInputNumber' }).vm.$emit('update:value', 25);
  await w
    .get('button.ant-btn-primary:not(.ant-input-search-button)')
    .trigger('click');
  expect(updateRules).toHaveBeenCalledWith({
    ...target,
    id: 41,
    version: 9,
    desc: ' fixed ',
    definition: {
      ...target,
      settings: { max_affect_rows: 25, execution_timeout_ms: 2000 },
      rules: [{ ...rules[0], enabled: false }, rules[1]],
    },
  });
  expect(record.definition.settings.max_affect_rows).toBe(10);
  expect(rules[0].enabled).toBe(true);
  w.unmount();
  feedback.mockRestore();
});
