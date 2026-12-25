import { expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import dayjs from 'dayjs';
import OperationsExecution from '../OperationsExecution.vue';

const until = dayjs().add(2, 'hour').startOf('minute');
const render = () => mount(OperationsExecution, {
  props: { target: '工单 42', until: until.unix(), busy: false },
  global: { plugins: [Antd], stubs: { AModal: { name: 'AModal', template: '<div><slot /></div>' } } },
});

it('only sends an immediate request after confirmation, and hides expired actions', async () => {
  const w = render();
  expect(w.text()).toContain('立即执行');
  expect(w.text()).toContain('定时执行');
  expect(w.emitted('execute')).toBeUndefined();
  w.getComponent({ name: 'APopconfirm' }).vm.$emit('confirm');
  expect(w.emitted('execute')).toEqual([[]]);
  await w.setProps({ until: 1 });
  expect(w.findAll('button')).toHaveLength(0);
  w.unmount();
});

it('never converts empty or out-of-window selections to immediate execution', async () => {
  const w = render();
  await w.findAll('button')[1].trigger('click');
  const modal = w.getComponent({ name: 'AModal' });
  const picker = w.getComponent({ name: 'ADatePicker' });
  for (const date of [undefined, dayjs().subtract(1, 'minute'), until]) {
    picker.vm.$emit('update:value', date);
    modal.vm.$emit('ok');
  }
  expect(w.emitted('execute')).toBeUndefined();
  const selected = until.subtract(1, 'hour');
  picker.vm.$emit('update:value', selected);
  modal.vm.$emit('ok');
  expect(w.emitted('execute')).toEqual([[selected.toISOString()]]);
  w.unmount();
});
