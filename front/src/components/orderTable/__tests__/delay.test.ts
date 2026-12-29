import { afterEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import { OrderState, type OrderTableData } from '@/types';
import i18n from '@/lang';
import Delay from '../delay.vue';

const post = vi.hoisted(() => vi.fn());
vi.mock('@/config/request', () => ({ COMMON_URI: '/api', request: { post } }));
enableAutoUnmount(afterEach);
afterEach(() => {
  post.mockReset();
});

function render(status: number, queue: string, after = '') {
  return mount(Delay, {
    props: {
      order: {
        status,
        work_id: 'W-1',
        queue_state: queue,
        queue_after: after,
        delay: 'manual',
        production_approver: 'reviewer',
      } as OrderTableData,
    },
    global: {
      plugins: [i18n],
      stubs: {
        'a-modal': {
          template: '<section><slot /><slot name="footer" /></section>',
        },
        'a-button': { template: '<button><slot /></button>' },
        'a-date-picker': true,
      },
    },
  });
}

it.each(['queued', 'sequenced', 'claimed', 'blocked', 'running'])(
  'sends %s to the cancellation endpoint and waits for acceptance',
  async (state) => {
    const waiting = state !== 'running';
    const w = render(waiting ? OrderState.WAIT : OrderState.PROCESS, state);
    await w.get('button').trigger('click');
    let finish!: (v: unknown) => void;
    post.mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    );
    const confirm = w.get('section button:last-child');
    await confirm.trigger('click');
    await confirm.trigger('click');
    expect(post).toHaveBeenCalledTimes(1);
    expect(post).toHaveBeenCalledWith('/api/audit/order/kill', {
      work_id: 'W-1',
      queue_only: waiting,
    });
    expect(w.emitted('changed')).toBeUndefined();
    finish({ data: { code: 1200 } });
    await flushPromises();
    expect(w.emitted('changed')).toHaveLength(1);
    expect(w.find('section').exists()).toBe(false);
  },
);

it('preserves the dialog on failure and never upgrades a stale cancellation to a kill', async () => {
  const w = render(OrderState.WAIT, 'queued', '2027-01-01 01:00');
  expect(w.get('button').text()).toBe(i18n.global.t('order.cancelSchedule'));
  await w.get('button').trigger('click');
  post.mockResolvedValueOnce({ data: { code: 1500 } });
  await w.get('section button:last-child').trigger('click');
  await flushPromises();
  expect(w.emitted('changed')).toBeUndefined();
  expect(w.find('section').exists()).toBe(true);
  await w.setProps({
    order: {
      ...w.props('order'),
      status: OrderState.PROCESS,
      queue_state: 'running',
    },
  });
  expect(w.find('section').exists()).toBe(false);
  expect(post).toHaveBeenCalledTimes(1);
});

it.each([
  [OrderState.WAIT, ''],
  [OrderState.PROCESS, 'cancelling'],
  [OrderState.ERROR, 'unknown'],
  [OrderState.SUCCESS, 'done'],
] as const)('hides controls in state %i / %s', (status, queue) => {
  expect(render(status, queue).find('button').exists()).toBe(false);
});
