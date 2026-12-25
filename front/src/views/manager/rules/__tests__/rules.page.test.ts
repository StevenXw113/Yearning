import { describe, it, expect, vi } from 'vitest';
import { nextTick } from 'vue';
import { addRules, updateRules, updateGlobalRules } from '@/apis/rules';

vi.mock(import('@/apis/rules'), async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/apis/rules')>();
  return {
    ...actual,
    getRulesList: vi.fn().mockResolvedValue({
      data: { payload: { DMLWhere: true, RuleLevel: { DMLWhere: 'warn' } } },
    }),
    updateRules: vi.fn().mockResolvedValue({ data: { code: 1200 } }),
    addRules: vi.fn().mockResolvedValue({ data: { code: 1200 } }),
    updateGlobalRules: vi.fn().mockResolvedValue({ data: { code: 1200 } }),
  };
});
import { flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import rules from '../rules.vue';
import { rule as ruleList, RULE_CATEGORIES } from '../rules';

// 规则总数随规则集增减，测试用实际条数而不是写死数字
const total = ruleList.length;

// 规则配置页行为检查:分类页签真渲染、点页签真过滤、搜索与页签叠加。
// 纯函数契约在 rules.test.ts 锁,这里锁组件装配(antd Segmented/i18n/表格联动)。
describe('rules.vue 分类页签', () => {
  const wrapper = mount(rules, {
    props: { desc: '测试', global: true },
    global: { plugins: [Antd, i18n] },
  });

  it('页签渲染所有选项,带 i18n 文案与计数(而非原始 key)', () => {
    const seg = wrapper.findComponent({ name: 'ASegmented' });
    expect(seg.exists()).toBe(true);
    const opts = seg.props('options') as { label: string; value: string }[];
    expect(opts).toHaveLength(RULE_CATEGORIES.length + 1);
    expect(opts[0].label).toContain('全部');
    expect(opts[0].label).toContain(String(total));
    // i18n 注册失败时 t() 会原样返回 key,这里确保拿到的是翻译文案
    expect(opts[1].label).not.toContain('ruleCat');
    expect(opts[1].label).toContain('语句');
  });

  it(`默认全部:表格渲染第一页且分页总数正确(${total} 条/页大小 20,Mongo 规则不在首页)`, () => {
    const text = wrapper.text();
    expect(text).toContain('DDLCheckTableComment');
    expect(text).toContain(String(total));
    expect(text).not.toContain('MongoForbidDangerous');
  });

  it('切到「表」分类:只剩表类规则', async () => {
    const seg = wrapper.findComponent({ name: 'ASegmented' });
    await seg.vm.$emit('update:value', 'table');
    const text = wrapper.text();
    expect(text).toContain('DDLCheckTableComment');
    expect(text).not.toContain('DMLWhere');
  });

  it('搜索与分类叠加:表分类下搜「注释」只剩表注释规则', async () => {
    const search = wrapper.findComponent({ name: 'AInputSearch' });
    await search.vm.$emit('search', '表注释');
    const text = wrapper.text();
    expect(text).toContain('DDLCheckTableComment');
    expect(text).not.toContain('DDLEnableForeignKey');
  });
});

describe('rules.vue engine namespaces', () => {
  it('HBase 查询级别单独保存，授权、白名单和脱敏显示固定策略', async () => {
    const wrapper = mount(rules, {
      props: { desc: 'read', engine: 'hbase', isAdd: true },
      global: { plugins: [Antd, i18n] },
    });
    const rows = wrapper.findAll('tbody tr.ant-table-row');
    expect(rows).toHaveLength(26);
    const rowFor = (id: string) =>
      rows.find((row) => row.find('code').text() === id)!;
    expect(wrapper.findAllComponents({ name: 'ASelect' })).toHaveLength(5);
    for (const id of ['HBaseAllowDropTable', 'HBaseAllowedTables']) {
      expect(rowFor(id).text()).toContain('拦截(错误)');
      expect(rowFor(id).findComponent({ name: 'ASelect' }).exists()).toBe(false);
    }
    const scan = rowFor('HBaseRequireLimit');
    const level = scan.findComponent({ name: 'ASelect' });
    expect(level.props('value')).toBe('');
    expect(level.props('options')).toEqual([
      { value: '', label: '默认(拦截)' },
      { value: 'error', label: '拦截(错误)' },
      { value: 'warn', label: '提示(警告)' },
      { value: 'observe', label: '观察(不拦)' },
    ]);
    await scan.findComponent({ name: 'ASwitch' }).vm.$emit('update:checked', true);
    await level.vm.$emit('change', 'warn');
    expect(level.props('value')).toBe('warn');
    const mask = rowFor('HBaseForceMask');
    expect(mask.text()).toContain('强制脱敏');
    await mask
      .findComponent({ name: 'ASwitch' })
      .vm.$emit('update:checked', true);
    await wrapper
      .find('button.ant-btn-primary:not(.ant-input-search-button)')
      .trigger('click');
    expect(vi.mocked(addRules).mock.lastCall?.[0]).toEqual({
      desc: 'read',
      dialect: 'hbase',
      scope: 'data_source',
      audit_role: {
        hbase: {
          HBaseForceMask: true,
          HBaseRequireLimit: true,
          RuleLevel: { HBaseRequireLimit: 'warn' },
        },
      },
    });
    wrapper.unmount();
  });
  it('PostgreSQL 名称与编号均可搜索，级别和开关按语义标识保存', async () => {
    const wrapper = mount(rules, {
      props: { desc: 'PostgreSQL', engine: 'postgres' },
      global: { plugins: [Antd, i18n] },
    });
    const search = wrapper.findComponent({ name: 'AInputSearch' });
    await search.vm.$emit('search', '通配字段查询检查');
    let row = wrapper.find('tbody tr.ant-table-row');
    expect(row.find('td').text()).toContain('通配字段查询检查');
    expect(row.find('code').text()).toBe('PostgresSelectStar');
    expect(row.text()).toContain('COUNT(*)');
    expect(row.findComponent({ name: 'ASwitch' }).props('checked')).toBe(false);
    await row
      .findComponent({ name: 'ASwitch' })
      .vm.$emit('update:checked', false);
    await row.findComponent({ name: 'ASelect' }).vm.$emit('change', 'observe');
    await search.vm.$emit('search', 'PostgresSelectStar');
    row = wrapper.find('tbody tr.ant-table-row');
    expect(row.find('td').text()).toContain('通配字段查询检查');
    expect(row.find('code').text()).toBe('PostgresSelectStar');
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.save').replace(/\s/g, ''),
      )!
      .trigger('click');
    expect(vi.mocked(updateRules).mock.lastCall?.[0].audit_role).toEqual({
      postgres: {
        RuleEnabled: { PostgresSelectStar: false },
        RuleLevel: { PostgresSelectStar: 'observe' },
      },
    });
    await search.vm.$emit('search', '破坏性结构变更');
    row = wrapper.find('tbody tr.ant-table-row');
    expect(row.findComponent({ name: 'ASwitch' }).props('disabled')).toBeFalsy();
    const level = row.findComponent({ name: 'ASelect' });
    await level.vm.$emit('change', 'error');
    expect(level.props('value')).toBe('error');
    await search.vm.$emit('search', '语句语法与边界检查');
    row = wrapper.find('tbody tr.ant-table-row');
    expect(row.findComponent({ name: 'ASelect' }).exists()).toBe(true);
    expect(row.findComponent({ name: 'ASwitch' }).props('disabled')).toBeFalsy();
    wrapper.unmount();
  });
  it.each([
    { engine: 'mysql' as const, audit: { DDLEnableDropTable: false } },
    { engine: 'postgres' as const, audit: { DDLEnableDropTable: false } },
    { engine: 'doris' as const, audit: { DDLEnableDropTable: false } },
    {
      engine: 'redis' as const,
      audit: { redis: { RedisForbidDangerous: false } },
    },
  ])('$engine 保留原有规则开关配置', async ({ engine, audit }) => {
    const wrapper = mount(rules, {
      props: { desc: 'rule settings', engine },
      global: { plugins: [Antd, i18n] },
    });
    const expected = JSON.parse(JSON.stringify(audit));
    (
      wrapper.vm as unknown as {
        onRules: (r: typeof audit, id: number) => void;
      }
    ).onRules(audit, 9);
    await nextTick();
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.save').replace(/\s/g, ''),
      )!
      .trigger('click');
    expect(vi.mocked(updateRules).mock.lastCall?.[0].audit_role).toEqual(
      expected,
    );
    wrapper.unmount();
  });

  it('开启删表拦截时保存原有允许开关的反向值和错误级别', async () => {
    const wrapper = mount(rules, {
      props: { desc: 'DDL', engine: 'mysql' },
      global: { plugins: [Antd, i18n] },
    });
    wrapper.vm.onRules({ DDLEnableDropTable: true }, 9);
    await wrapper.findComponent({ name: 'AInputSearch' }).vm.$emit('search', 'DDLEnableDropTable');
    const row = wrapper.find('tbody tr.ant-table-row');
    const toggle = row.findComponent({ name: 'ASwitch' });
    expect(toggle.props('checked')).toBe(false);
    await toggle.vm.$emit('update:checked', true);
    await row.findComponent({ name: 'ASelect' }).vm.$emit('change', 'error');
    await wrapper.find('button.ant-btn-primary:not(.ant-input-search-button)').trigger('click');
    expect(vi.mocked(updateRules).mock.lastCall?.[0].audit_role).toEqual({
      DDLEnableDropTable: false,
      RuleLevel: { DDLEnableDropTable: 'error' },
    });
    wrapper.unmount();
  });

  it('creates rules without version fields even on the MySQL tab', async () => {
    const wrapper = mount(rules, {
      props: { desc: 'new rules', isAdd: true, engine: 'mysql' },
      global: { plugins: [Antd, i18n] },
    });
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.save').replace(/\s/g, ''),
      )!
      .trigger('click');
    expect(vi.mocked(addRules).mock.lastCall?.[0]).toMatchObject({
      desc: 'new rules',
    });
    expect(vi.mocked(addRules).mock.lastCall?.[0].audit_role).toEqual({});
    wrapper.unmount();
  });

  it('saves global SQL rules without version metadata', async () => {
    const wrapper = mount(rules, {
      props: { desc: '', global: true, engine: 'mysql' },
      global: { plugins: [Antd, i18n] },
    });
    await flushPromises();
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.save').replace(/\s/g, ''),
      )!
      .trigger('click');
    expect(vi.mocked(updateGlobalRules).mock.lastCall?.[0]).toEqual({
      DMLWhere: true,
      RuleLevel: { DMLWhere: 'warn' },
    });
    wrapper.unmount();
  });

  it('preserves canonical namespace configuration without version fields', async () => {
    const wrapper = mount(rules, {
      props: { desc: 'unsupported', engine: 'mysql' },
      global: { plugins: [Antd, i18n] },
    });
    const audit = {
      mongodb: { MongoForbidEmptyFilter: true },
      redis: { RedisCommandSyntax: true },
    };
    (
      wrapper.vm as unknown as {
        onRules: (r: typeof audit, id: number) => void;
      }
    ).onRules(audit, 8);
    await wrapper
      .findAllComponents({ name: 'AButton' })
      .find(
        (button) =>
          button.text().replace(/\s/g, '') ===
          i18n.global.t('common.save').replace(/\s/g, ''),
      )!
      .trigger('click');
    const saved = vi.mocked(updateRules).mock.lastCall?.[0].audit_role;
    expect(saved).toEqual(audit);
    expect(saved?.mongodb).not.toHaveProperty('version');
    expect(saved?.redis).not.toHaveProperty('version');
    wrapper.unmount();
  });

  it.each([
    {
      engine: 'mongo' as const,
      namespace: 'mongodb',
      name: 'MongoForbidEmptyFilter',
      other: 'redis',
    },
    {
      engine: 'redis' as const,
      namespace: 'redis',
      name: 'RedisCommandSyntax',
      other: 'mongodb',
    },
  ])(
    'reads and saves $namespace switches and levels without flattening',
    async ({ engine, namespace, name, other }) => {
      const wrapper = mount(rules, {
        props: { desc: 'namespaced', engine },
        global: { plugins: [Antd, i18n] },
      });
      const audit = {
        DMLWhere: true,
        RuleLevel: { DMLWhere: 'warn' },
        [namespace]: {
          [name]: true,
          RuleLevel: { [name]: 'observe' },
        },
        [other]: {},
      };
      (
        wrapper.vm as unknown as {
          onRules: (r: typeof audit, id: number) => void;
        }
      ).onRules(audit, 7);
      await nextTick();
      const row = wrapper
        .findAll('tbody tr')
        .find((row) => row.text().includes(name));
      expect(row, name).toBeTruthy();
      expect(row!.findComponent({ name: 'ASwitch' }).props('checked')).toBe(
        true,
      );
      expect(row!.findComponent({ name: 'ASelect' }).props('value')).toBe(
        'observe',
      );
      await row!
        .findComponent({ name: 'ASwitch' })
        .vm.$emit('update:checked', false);
      await row!.findComponent({ name: 'ASelect' }).vm.$emit('change', 'warn');
      await wrapper
        .findAllComponents({ name: 'AButton' })
        .find(
          (button) =>
            button.text().replace(/\s/g, '') ===
            i18n.global.t('common.save').replace(/\s/g, ''),
        )!
        .trigger('click');
      const calls = vi.mocked(updateRules).mock.calls;
      const payload = calls[calls.length - 1][0].audit_role;
      expect(payload).toMatchObject({
        DMLWhere: true,
        RuleLevel: { DMLWhere: 'warn' },
        [namespace]: {
          [name]: false,
          RuleLevel: { [name]: 'warn' },
        },
        [other]: {},
      });
      expect(payload).not.toHaveProperty(name);
      expect(payload[namespace]).not.toHaveProperty('version');
      expect(payload.RuleLevel).not.toHaveProperty(name);
      await row!.findComponent({ name: 'ASelect' }).vm.$emit('change', '');
      await wrapper
        .findAllComponents({ name: 'AButton' })
        .find(
          (button) =>
            button.text().replace(/\s/g, '') ===
            i18n.global.t('common.save').replace(/\s/g, ''),
        )!
        .trigger('click');
      const afterDefault = calls[calls.length - 1][0].audit_role;
      expect(
        (afterDefault[namespace] as { RuleLevel: Record<string, string> })
          .RuleLevel,
      ).not.toHaveProperty(name);
      wrapper.unmount();
    },
  );
});
