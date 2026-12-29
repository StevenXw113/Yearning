import { defineComponent } from 'vue';
import { createPinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, shallowMount } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { useUserStore } from '@/store';
import i18n from '@/lang';
import QueryList from '@/views/server/query/list.vue';

const socket = vi.hoisted(() => ({
  receive: vi.fn() as (rows: unknown[]) => void,
}));
vi.mock('@vueuse/core', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@vueuse/core')>()),
  useWebSocket: (
    _url: unknown,
    options: { onMessage: (ws: unknown, event: { data: string }) => void },
  ) => {
    socket.receive = (rows) =>
      options.onMessage(null, {
        data: JSON.stringify({ payload: { data: rows, page: 1 } }),
      });
    return {};
  },
}));
enableAutoUnmount(afterEach);

describe('query deep links', () => {
  it('opens only a matching personal result once, never on a periodic refresh or in shared scope', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/server/query/list', component: QueryList }],
    });
    await router.push('/server/query/list?scope=mine&work_id=57');
    const pinia = createPinia();
    useUserStore(pinia).account.user = 'tester';
    const profile = vi.fn();
    shallowMount(QueryList, {
      global: {
        plugins: [pinia, router, i18n],
        stubs: {
          'QueryProfile': defineComponent({
            setup(_props, { expose }) {
              expose({ profile });
              return () => null;
            },
          }),
          'a-card': { template: '<div />' },
          'a-alert': true,
          'c-table': true,
          'a-space': true,
          'a-button': true,
          'a-popconfirm': true,
          'a-tag': true,
        },
      },
    });
    const order = { work_id: '57', username: 'tester' };
    socket.receive([
      { ...order, username: 'other' },
      { ...order, work_id: '57-1' },
    ]);
    expect(profile).not.toHaveBeenCalled();
    socket.receive([order]);
    socket.receive([order]);
    expect(profile).toHaveBeenCalledWith(order);
    await router.push('/server/query/list?work_id=57');
    socket.receive([order]);
    expect(profile).toHaveBeenCalledTimes(1);
  });
});
