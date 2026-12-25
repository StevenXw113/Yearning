import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import { useOrderStore } from '@/store/module/order';
import CTable from '@/components/table/table.vue';
import Results from '../results.vue';
import {
  getOrderResult,
  getOrderRollSQLS,
  userPostOrder,
} from '@/apis/orderPostApis';
import { querySourceList } from '@/apis/source';

vi.mock('@/apis/orderPostApis', () => ({
  getOrderResult: vi.fn(),
  getOrderRollSQLS: vi.fn(),
  userPostOrder: vi.fn(),
}));
vi.mock('@/apis/source', () => ({ querySourceList: vi.fn() }));

afterEach(() => vi.clearAllMocks());

async function showResults(
  record: Record<string, unknown>,
  dbType = 2,
  tp = 'record',
  recovery = '',
) {
  vi.mocked(getOrderResult).mockResolvedValue({
    data: { payload: { record: [record], count: 1 } },
  } as never);
  vi.mocked(getOrderRollSQLS).mockResolvedValue({
    data: {
      payload: {
        sql: recovery ? [{ sql: '', recovery_plan: recovery }] : [],
        count: recovery ? 1 : 0,
      },
    },
  } as never);
  vi.mocked(querySourceList).mockResolvedValue({
    data: { payload: [{ source_id: 'source', db_type: dbType }] },
  } as never);
  const pinia = createPinia();
  const store = useOrderStore(pinia);
  store.order = { ...store.order, source_id: 'source', type: 1 };
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:tp', component: { template: '<div />' } }],
  });
  await router.push('/' + tp);
  const wrapper = mount(Results, {
    props: { workId: 'work', status: 1 },
    global: { plugins: [pinia, router, Antd, i18n], components: { CTable } },
  });
  await flushPromises();
  return wrapper;
}

describe('execution results', () => {
  it('shows Mongo document counts and partial execution in Chinese', async () => {
    const wrapper = await showResults({
      sql: 'mongo command',
      state: '已执行',
      affect_row: 0,
      execution_state: 'partial',
      affected: 3,
      affected_known: true,
      affect_unit: 'document',
    });
    const row = wrapper.find('tbody tr');
    expect(row.text()).toContain('部分完成');
    expect(row.text()).toContain('3 个文档');
    expect(row.text()).not.toContain('已执行');
    expect(wrapper.text()).toContain('影响数量');
    wrapper.unmount();
  });
  it.each([
    {
      name: 'Redis key counts',
      dbType: 3,
      record: {
        execution_state: 'succeeded',
        affected: 2,
        affected_known: true,
        affect_unit: 'key',
      },
      state: '执行成功',
      count: '2 个键',
    },
    {
      name: 'a known zero',
      dbType: 2,
      record: {
        execution_state: 'succeeded',
        affected: 0,
        affected_known: true,
        affect_unit: 'document',
      },
      state: '执行成功',
      count: '0 个文档',
    },
    {
      name: 'an uncertain count after success',
      dbType: 3,
      record: {
        execution_state: 'succeeded',
        affected: 7,
        affected_known: false,
        affect_unit: 'key',
      },
      state: '执行成功',
      count: '未知',
    },
    {
      name: 'an unknown outcome',
      dbType: 3,
      record: {
        execution_state: 'unknown',
        affected: 0,
        affected_known: false,
        affect_unit: 'key',
      },
      state: '结果未知',
      count: '未知',
    },
    {
      name: 'a failed execution',
      dbType: 2,
      record: {
        execution_state: 'failed',
        affected_known: false,
        affect_unit: 'document',
      },
      state: '执行失败',
      count: '未知',
    },
    {
      name: 'an unstarted execution',
      dbType: 2,
      record: {
        execution_state: 'not_started',
        affected_known: false,
        affect_unit: 'document',
      },
      state: '未开始',
      count: '未知',
    },
    {
      name: 'MySQL historical columns with new empty defaults',
      dbType: 0,
      record: {
        execution_state: '',
        affected: 0,
        affected_known: false,
        affect_unit: '',
      },
      state: '已执行',
      count: '99',
    },
    {
      name: 'MySQL row units',
      dbType: 0,
      record: {
        execution_state: 'succeeded',
        affected: 8,
        affected_known: true,
        affect_unit: 'row',
      },
      state: '执行成功',
      count: '8 行',
    },
    {
      name: 'MySQL real execution state',
      dbType: 0,
      record: {
        execution_state: 'failed',
        affected: 0,
        affected_known: false,
        affect_unit: 'row',
      },
      state: '执行失败',
      count: '未知',
    },
    {
      name: 'MySQL unknown count after success',
      dbType: 0,
      record: {
        execution_state: 'succeeded',
        affected: 0,
        affected_known: false,
        affect_unit: 'row',
      },
      state: '执行成功',
      count: '未知',
    },
  ])('displays $name', async ({ record, dbType, state, count }) => {
    const wrapper = await showResults(
      { sql: 'command', state: '已执行', affect_row: 99, ...record },
      dbType,
    );
    const cells = wrapper.find('tbody tr').findAll('td');
    expect(cells[2].text()).toBe(state);
    expect(cells[3].text()).toBe(count);
    wrapper.unmount();
  });

  it.each([
    { dbType: 2, engine: 'mongodb' },
    { dbType: 3, engine: 'redis' },
  ])(
    'renders $engine recovery JSON as read-only information without submitting rollback',
    async ({ dbType, engine }) => {
      const plan = JSON.stringify({
        engine,
        mode: 'manual_review',
        source_id: 'source-example',
        source_fingerprint: 'example-fingerprint',
        work_id: 'work-example',
        database: 'example',
        created_at: '2026-11-28T00:00:00Z',
        expires_at: '2026-11-29T00:00:00Z',
        requires_manual_approval: true,
        candidate: '<script>alert(1)</script>',
      });
      const wrapper = await showResults(
        {
          sql: 'command',
          state: '',
          execution_state: 'succeeded',
          affected: 1,
          affected_known: true,
          affect_unit: 'document',
        },
        dbType,
        'audit',
        plan,
      );
      const panel = wrapper
        .findAll('.ant-collapse-header')
        .find((header) => header.text().includes('恢复计划'));
      expect(panel).toBeTruthy();
      await panel!.trigger('click');
      await flushPromises();
      expect(wrapper.find('pre').text()).toContain(plan);
      expect(wrapper.find('script').exists()).toBe(false);
      expect(wrapper.text()).toContain('manual_review');
      expect(wrapper.text()).toContain('仅供人工核对');
      expect(wrapper.text()).toContain('不保证事务性或并发安全恢复');
      expect(wrapper.text()).toContain('24 小时有效期仅供人工审核参考');
      expect(wrapper.text()).toContain('服务端未提供恢复执行审批 API');
      expect(wrapper.text()).not.toContain(
        i18n.global.t('order.profile.results.commit.rollback'),
      );
      expect(userPostOrder).not.toHaveBeenCalled();
      wrapper.unmount();
    },
  );
  it.each([1, 4, 5])(
    'does not submit rollback SQL on db type %s',
    async (dbType) => {
      const wrapper = await showResults(
        { sql: 'example', state: '已执行', affect_row: 1 },
        dbType,
        'audit',
      );
      expect(wrapper.text()).not.toContain(
        i18n.global.t('order.profile.results.commit.rollback'),
      );
      wrapper.unmount();
    },
  );
  it('retains the existing MySQL rollback submission entry', async () => {
    const wrapper = await showResults(
      { sql: 'update example', state: '已执行', affect_row: 1 },
      0,
      'audit',
    );
    expect(
      wrapper
        .findAll('button')
        .some(
          (button) =>
            button.text() ===
            i18n.global.t('order.profile.results.commit.rollback'),
        ),
    ).toBe(true);
    expect(userPostOrder).not.toHaveBeenCalled();
    wrapper.unmount();
  });
});
