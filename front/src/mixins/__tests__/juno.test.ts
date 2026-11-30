import { afterEach, describe, expect, expectTypeOf, it } from 'vitest';
import { enableAutoUnmount, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import CTable from '@/components/table/table.vue';
import juno from '../juno';
import type { SQLTesting } from '@/types';
import type { AffectUnit } from '@/types/execution';

enableAutoUnmount(afterEach);

describe('SQL detection affected counts', () => {
  it.each([
    {
      name: 'Redis MSET estimate',
      record: { affected: 2, affected_known: false, affect_unit: 'key' },
      expected: '预计影响 2 个键',
    },
    {
      name: 'Redis zero estimate',
      record: { affected: 0, affected_known: false, affect_unit: 'key' },
      expected: '预计影响 0 个键',
    },
    {
      name: 'Redis missing estimate',
      record: { affected_known: false, affect_unit: 'key' },
      expected: '未知',
    },
    {
      name: 'Redis known count',
      record: { affected: 2, affected_known: true, affect_unit: 'key' },
      expected: '2 个键',
    },
    {
      name: 'historical MySQL count',
      record: { affect_rows: '99' },
      expected: '99',
    },
    {
      name: 'numeric MySQL count',
      record: { affect_rows: 12 },
      expected: '12',
    },
    {
      name: 'MySQL count with new empty defaults',
      record: {
        affect_rows: 7,
        affected: 0,
        affected_known: false,
        affect_unit: '',
      },
      expected: '7',
    },
  ])('renders $name in the shared detection table', ({ record, expected }) => {
    const { col } = juno();
    const wrapper = mount(CTable, {
      props: {
        tblRef: {
          col: col as any,
          data: [{
            status: 0,
            level: 3,
            error: '',
            sql: 'MSET a 1 b 2',
            affect_rows: 0,
            ...record,
          }],
          pageCount: 1,
          hidePagination: true,
          resizable: true,
        },
      },
      global: { plugins: [Antd, i18n] },
    });
    expect(wrapper.find('tbody tr.ant-table-row').findAll('td')[4].text()).toBe(expected);
  });

  it('types detection metadata without redefining execution contracts', () => {
    expectTypeOf<SQLTesting['affected']>().toEqualTypeOf<number | undefined>();
    expectTypeOf<SQLTesting['affected_known']>().toEqualTypeOf<boolean | undefined>();
    expectTypeOf<SQLTesting['affect_unit']>().toEqualTypeOf<AffectUnit | '' | undefined>();
  });
});
