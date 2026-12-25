import { afterEach, expect, it } from 'vitest';
import { enableAutoUnmount, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import { orderListFilters } from '@/lib/orderListFilters';
import OrderTableSearch from '../orderTableSearch.vue';

enableAutoUnmount(afterEach);
const render = (narrow = false) =>
  mount(OrderTableSearch, {
    global: { plugins: [Antd, i18n] },
    props: {
      initialExpr: orderListFilters({ days: '30', type: '0', status: '2' }),
      narrow,
      sources: [{ value: 'orders' }],
      engines: [{ value: 'MySQL' }],
    },
  });

it('keeps unsubmitted edits out of polling and clears every websocket filter on reset', async () => {
  const w = render();
  const input = w.get('.main-filters input');
  await input.setValue(' 34-2 ');
  const more = w.get('.actions button.ant-btn-link');
  await more.trigger('click');
  expect(more.attributes('aria-expanded')).toBe('true');
  await w.get('.more-filters input').setValue(' index ');
  const selects = w.findAllComponents({ name: 'ASelect' });
  selects[0].vm.$emit('update:value', 0);
  selects[2].vm.$emit('update:value', 'orders');
  selects[3].vm.$emit('update:value', 'MySQL');
  selects[4].vm.$emit('update:value', 3);
  await more.trigger('click');
  expect(more.text()).toContain('(4)');
  expect(w.emitted('search')).toBeUndefined();
  await w.get('form').trigger('submit');
  await input.setValue('99');
  expect(w.emitted('search')?.[0][0]).toMatchObject({
    type: 0,
    status: 0,
    work_id: '34-2',
    text: 'index',
    source: 'orders',
    change_engine: 'MySQL',
    risk_level: 3,
    picker: w.props('initialExpr').picker,
  });
  await w.get('.actions button:nth-child(2)').trigger('click');
  expect(w.emitted('search')?.[1][0]).toEqual({
    ...orderListFilters({}),
    picker: [],
    source: '',
    change_engine: '',
    risk_level: 0,
  });
});

it('sends minute precision from mobile and clears both dates without mutating the route defaults', async () => {
  const w = render(true);
  const dates = w.findAll('input[type="datetime-local"]');
  await dates[0].setValue('2026-02-04T08:15');
  await dates[1].setValue('2026-02-04T18:05');
  await w.get('form').trigger('submit');
  expect(w.emitted('search')?.[0][0]).toMatchObject({
    picker: ['2026-02-04 08:15', '2026-02-04 18:05'],
  });
  await dates[0].setValue('');
  await dates[1].setValue('');
  await w.get('form').trigger('submit');
  expect(w.emitted('search')?.[1][0]).toMatchObject({ picker: [] });
  expect(w.props('initialExpr').picker).toHaveLength(2);
});

it('includes the submitter in audit searches and clears it on reset', async () => {
  const w = render();
  await w.setProps({ audit: true });
  await w.get('.actions button.ant-btn-link').trigger('click');
  await w.get('.audit-filters input').setValue(' demo ');
  await w.get('form').trigger('submit');
  expect(w.emitted('search')?.[0][0]).toMatchObject({ username: 'demo' });
  await w.get('.actions button:nth-child(2)').trigger('click');
  expect(w.emitted('search')?.[1][0]).toMatchObject({ username: '' });
});

it('searches records by description without unsupported ID, submitter or source controls', async () => {
  const w = render();
  await w.setProps({ record: true });
  await w.get('.actions button.ant-btn-link').trigger('click');
  expect(w.findAll('.more-filters .ant-input')).toHaveLength(0);
  expect(w.findAllComponents({ name: 'ASelect' })).toHaveLength(4);
  await w.get('.main-filters input').setValue(' index ');
  await w.get('form').trigger('submit');
  expect(w.emitted('search')?.[0][0]).toMatchObject({
    text: 'index',
    work_id: '',
    username: '',
    source: '',
  });
});
