import { afterEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd, { Table } from 'ant-design-vue';
import i18n from '@/lang';
import CTable from '../table.vue';

enableAutoUnmount(afterEach);
const render = (fn: () => Promise<void>) =>
  mount(CTable, {
    props: {
      tblRef: { col: [{ dataIndex: 'name' }], data: [], pageCount: 100, fn },
    },
    global: { plugins: [Antd, i18n] },
  });

it('offers an inline retry after a rejected request and clears it on success', async () => {
  const fn = vi
    .fn(() => Promise.resolve())
    .mockRejectedValueOnce(new Error('offline'));
  const wrapper = render(fn);
  await flushPromises();
  await wrapper.get('.ant-alert button').trigger('click');
  await flushPromises();
  expect(fn).toHaveBeenCalledTimes(2);
  expect(wrapper.find('.ant-alert').exists()).toBe(false);
  expect(wrapper.getComponent(Table).props('loading')).toBe(false);
});

it('returns to the first page when the page size changes or a new search starts', async () => {
  const fn = vi.fn(() => Promise.resolve());
  const wrapper = render(fn);
  await flushPromises();
  const table = wrapper.getComponent(Table);
  table.vm.$emit('change', { current: 3, pageSize: 10 });
  expect(fn).toHaveBeenLastCalledWith(
    expect.objectContaining({ current: 3, pageSize: 10 }),
  );
  table.vm.$emit('change', { current: 3, pageSize: 20 });
  expect(fn).toHaveBeenLastCalledWith(
    expect.objectContaining({ current: 1, pageSize: 20 }),
  );
  table.vm.$emit('change', { current: 2, pageSize: 20 });
  await wrapper.vm.manual(true);
  expect(table.props('pagination')).toMatchObject({ current: 1, pageSize: 20 });
});
