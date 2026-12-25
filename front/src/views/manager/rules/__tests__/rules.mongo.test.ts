import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import Rules from '../rules.vue';
import { RULE_ENGINES } from '../rules';

describe('规则名称与级别', () => {
  it.each(RULE_ENGINES)('$label 名称列展示中文名称及规则编号', ({ key }) => {
    const wrapper = mount(Rules, {
      props: { desc: '测试', engine: key },
      global: { plugins: [Antd, i18n] },
    });
    const rows = wrapper.findAll('tbody tr.ant-table-row');
    expect(rows.length).toBeGreaterThan(0);
    for (const row of rows) {
      const nameCell = row.find('td');
      expect(nameCell.find('.ant-tag').exists()).toBe(false);
      expect(nameCell.find('div').text()).toMatch(/[\u4e00-\u9fff]/);
      expect(nameCell.find('code').text()).toMatch(/^[A-Za-z0-9-]+$/);
    }
    wrapper.unmount();
  });

  it.each([
    { engine: 'mysql' as const, name: 'DDLEnableDropTable' },
    { engine: 'mongo' as const, name: 'MongoForbidDropCollection' },
    { engine: 'redis' as const, name: 'RedisForbidDangerous' },
    { engine: 'doris' as const, name: 'DDLForbidTruncate' },
  ])(
    '$engine 高危规则可以开启并选择拦截级别',
    async ({ engine, name }) => {
      const wrapper = mount(Rules, {
        props: { desc: '测试', engine },
        global: { plugins: [Antd, i18n] },
      });
      await wrapper.vm.$nextTick();
      expect(wrapper.text()).not.toContain('mongo.multi_write');
      expect(wrapper.text()).not.toContain('mongo.collection.drop');
      expect(wrapper.text()).not.toContain('mongo.account.privilege');
      const row = wrapper
        .findAll('tbody tr')
        .find((r) => r.text().includes(name))!;
      const control = row.findComponent({ name: 'ASwitch' });
      expect(control.props('disabled')).toBeFalsy();
      await control.vm.$emit('update:checked', true);
      expect(control.props('checked')).toBe(true);
      const level = row.findComponent({ name: 'ASelect' });
      expect(level.props('options')).toContainEqual({
        value: 'error',
        label: '拦截(错误)',
      });
      await level.vm.$emit('change', 'error');
      expect(level.props('value')).toBe('error');
      wrapper.unmount();
    },
  );
});
