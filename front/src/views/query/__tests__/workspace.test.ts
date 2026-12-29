import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { encode } from '@msgpack/msgpack';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import { wsHeartbeat } from '@/socket';
import Tree from '../tree.vue';
import Results from '../table.vue';

const { detail, socket, done } = vi.hoisted(() => ({
  detail: vi.fn(),
  done: vi.fn(),
  socket: {
    send: vi.fn(),
    ws: Object.assign(new EventTarget(), { readyState: 1, close: vi.fn() }),
  },
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({
    query: { source_id: 'local', source: 'example', db_type: '3' },
  }),
}));
vi.mock('@/apis/objects', () => ({ inspectObject: vi.fn() }));
vi.mock('@/apis/query', () => ({
  querySchemaList: async () => ({
    data: {
      code: 1200,
      payload: ['db0', 'db1'].map((key) => ({ key, title: key, db_type: 3 })),
    },
  }),
  queryTable: async () => ({
    data: {
      code: 1200,
      payload: {
        table: ['account:123', 'cart:123'].map((key) => ({ key, title: key })),
      },
    },
  }),
  queryRedisKey: detail,
}));
vi.mock('@/store', () => ({
  useCommonStore: () => ({
    SET_SCHEMA: vi.fn(),
    SET_SCHEMA_List: vi.fn(),
    sock: socket,
    SET_SPINNING: vi.fn(),
    SET_DISABLED_SPINNING: done,
  }),
}));
const global = { plugins: [Antd, i18n] };
const redis = {
  type: 'string',
  key: 'account:123',
  sql: 'GET account:123',
  ttl: -1,
  encoding: 'int',
};
const preview = { title: redis.key, schema: 'db0', sql: redis.sql, redis };
const reply = async (body: object) => {
  socket.ws.dispatchEvent(
    new MessageEvent('message', {
      data: new Blob([Uint8Array.from(encode(body))]),
    }),
  );
  await flushPromises();
};
beforeEach(() => {
  vi.clearAllMocks();
  socket.ws.readyState = 1;
  detail.mockResolvedValue({ data: { code: 1200, payload: redis } });
});

describe('查询工单对象浏览', () => {
  it('筛选并恢复展开的库，同名键按所属库查看', async () => {
    const wrapper = mount(Tree, { global });
    await flushPromises();
    for (const db of wrapper.findAll('.database')) {
      await db.trigger('click');
      await flushPromises();
    }
    const search = wrapper.get('input.ant-input');
    await search.setValue('ACCOUNT');
    expect(wrapper.findAll('.object')).toHaveLength(2);
    await wrapper.get('.object').trigger('click');
    await flushPromises();
    expect(detail).toHaveBeenCalledWith('local', 'db0', redis.key);
    expect(wrapper.emitted('showTableRef')).toEqual([[preview]]);
    await search.setValue('not-found');
    expect(wrapper.findAll('.object')).toHaveLength(0);
    await search.trigger('keydown', { key: 'Escape' });
    expect(wrapper.findAll('.object')).toHaveLength(4);
    wrapper.unmount();
  });
  it('快速选择另一个键后不展示先前请求的迟到响应', async () => {
    const wrapper = mount(Tree, { global });
    await flushPromises();
    await wrapper.get('.database').trigger('click');
    await flushPromises();
    let resolveFirst!: (data: unknown) => void;
    detail.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFirst = resolve;
        }),
    );
    const cart = { ...redis, key: 'cart:123', sql: 'GET cart:123' };
    detail.mockResolvedValueOnce({ data: { code: 1200, payload: cart } });
    for (const node of wrapper.findAll('.object')) await node.trigger('click');
    resolveFirst({ data: { code: 1200, payload: redis } });
    await flushPromises();
    expect(wrapper.emitted('showTableRef')).toEqual([
      [{ title: cart.key, schema: 'db0', sql: cart.sql, redis: cart }],
    ]);
    wrapper.unmount();
  });
  it('键值和属性同时可见，心跳不结束查询，出错后不保留过期结果或导出权限', async () => {
    const wrapper = mount(Results, {
      global,
      props: { id: 'preview', height: 300 },
    });
    expect(wrapper.text()).toBe('');
    wrapper.vm.runResults('db0', redis.sql, preview);
    expect(wrapper.emitted('sent')).toEqual([['db0', redis.sql]]);
    await reply({ heartbeat: 'pong' });
    expect(done).not.toHaveBeenCalled();
    await reply({
      export: true,
      query_time: 616,
      results: [
        {
          field: [{ title: 'value', dataIndex: 'value' }],
          data: [{ value: 1024 }],
        },
      ],
    });
    expect(wrapper.get('.cell').text()).toBe('1024');
    expect(wrapper.get('.metadata').text()).toContain('永不过期');
    expect(wrapper.get('.duration').text()).toContain('616 ms');
    expect(wrapper.find('.ant-pagination').exists()).toBe(false);
    expect(wrapper.find('.result-tools button').exists()).toBe(true);
    wrapper.vm.runResults('db0', 'GET other');
    await reply({ error: 'Access denied' });
    expect(wrapper.text()).toContain('Access denied');
    expect(wrapper.text()).not.toContain('1024');
    expect(wrapper.find('button').exists()).toBe(false);
    wrapper.unmount();
  });
  it('只在截断的结果页显示导出范围提示', async () => {
    const wrapper = mount(Results, {
      global,
      props: { id: 'query', height: 300 },
    });
    wrapper.vm.runResults('demo', 'SELECT 1; SELECT 2');
    const rows = {
      field: [{ title: 'id', dataIndex: 'id' }],
      data: [{ id: 1 }],
    };
    await reply({
      truncated: true,
      export: true,
      results: [
        { ...rows, truncated: true },
        { ...rows, truncated: false },
      ],
    });
    expect(wrapper.text()).toContain('导出只包含当前结果集已返回的行');
    await wrapper.findAll('.ant-tabs-tab')[1].trigger('click');
    await flushPromises();
    expect(wrapper.text()).not.toContain('仅显示部分结果');
    wrapper.unmount();
  });
  it('实际断线时解锁查询，不重发 SQL，重连后能重新查询', async () => {
    const wrapper = mount(Results, {
      global,
      props: { id: 'preview', height: 300 },
    });
    wrapper.vm.runResults('demo', 'SELECT 1');
    const previous = socket.ws;
    socket.ws = Object.assign(new EventTarget(), {
      readyState: 1,
      close: vi.fn(),
    });
    previous.dispatchEvent(new Event('close'));
    await flushPromises();
    expect(done).toHaveBeenCalledOnce();
    expect(wrapper.find('.ant-alert-error').exists()).toBe(true);
    expect(socket.send).toHaveBeenCalledTimes(1);
    wrapper.vm.runResults('demo', 'SELECT 2');
    await reply({
      error: '',
      results: [
        { field: [{ title: 'id', dataIndex: 'id' }], data: [{ id: 2 }] },
      ],
    });
    expect(wrapper.get('.cell').text()).toBe('2');
    expect(done).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });
  it('心跳定时器在浏览器范围内，长查询执行期间不会向服务端堆积 ping', () => {
    vi.useFakeTimers();
    try {
      let busy = false;
      const heartbeat = wsHeartbeat({
        canPing: () => !busy,
        pongTimeout: 30000,
      });
      expect(wsHeartbeat().pongTimeout).toBeLessThanOrEqual(2147483647);
      expect(heartbeat.pongTimeout).toBe(30000);
      const ping = vi.fn();
      const timer = heartbeat.scheduler(ping);
      timer.resume();
      vi.advanceTimersByTime(5000);
      expect(ping).toHaveBeenCalledOnce();
      busy = true;
      vi.advanceTimersByTime(65000);
      expect(ping).toHaveBeenCalledOnce();
      busy = false;
      vi.advanceTimersByTime(5000);
      expect(ping).toHaveBeenCalledTimes(2);
      timer.pause();
    } finally {
      vi.useRealTimers();
    }
  });
  it('长时间无回包时关闭旧连接并忽略迟到的结果', async () => {
    const wrapper = mount(Results, {
      global,
      props: { id: 'preview', height: 300 },
    });
    vi.useFakeTimers();
    try {
      wrapper.vm.runResults('demo', 'SELECT 1');
      vi.advanceTimersByTime(65_000);
      expect(socket.ws.close).not.toHaveBeenCalled();
      vi.advanceTimersByTime(25_000);
      expect(socket.ws.close).toHaveBeenCalledOnce();
      expect(done).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
    }
    await reply({ error: 'late response' });
    expect(wrapper.get('.ant-alert-error').text()).toContain('超时');
    expect(done).toHaveBeenCalledOnce();
    wrapper.unmount();
  });
  it('连接中断导致发送失败时不记录历史', () => {
    const wrapper = mount(Results, {
      global,
      props: { id: 'preview', height: 300 },
    });
    socket.send.mockReturnValueOnce(false);
    wrapper.vm.runResults('db0', redis.sql, preview);
    expect(socket.send).toHaveBeenCalledOnce();
    expect(wrapper.emitted('sent')).toBeUndefined();
    wrapper.unmount();
  });
  it('未连接时不缓存查询以免重连后意外执行', async () => {
    const wrapper = mount(Results, {
      global,
      props: { id: 'preview', height: 300 },
    });
    socket.ws.readyState = 0;
    wrapper.vm.runResults('db0', redis.sql, preview);
    await flushPromises();
    expect(socket.send).not.toHaveBeenCalled();
    expect(wrapper.emitted('sent')).toBeUndefined();
    expect(wrapper.find('.ant-alert-error').exists()).toBe(true);
    wrapper.unmount();
  });
});
