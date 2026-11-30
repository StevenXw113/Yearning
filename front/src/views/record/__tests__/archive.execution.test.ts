import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount, enableAutoUnmount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import Archive from '../archive.vue';
import { getArchiveDetail, getArchiveList } from '@/apis/record';

vi.mock('@/apis/record', () => ({
  getArchiveDetail: vi.fn(),
  getArchiveList: vi.fn(),
}));
enableAutoUnmount(afterEach);
afterEach(() => vi.clearAllMocks());

async function showArchive(records: Record<string, unknown>[], recovery = '') {
  vi.mocked(getArchiveList).mockResolvedValue({
    data: {
      payload: { total: 1, payload: [{ work_id: 'archived', status: 1 }] },
    },
  } as never);
  vi.mocked(getArchiveDetail).mockResolvedValue({
    data: {
      payload: {
        order: { work_id: 'archived' },
        records,
        rollbacks: recovery ? [{ sql: '', recovery_plan: recovery }] : [],
        details: [],
        comments: [],
      },
    },
  } as never);
  const wrapper = mount(Archive, {
    global: {
      plugins: [Antd, i18n],
      stubs: {
        // Keep row selection and tab content real; omit the drawer's portal/animation.
        ADrawer: {
          props: ['open'],
          template: '<section v-if="open"><slot /></section>',
        },
      },
    },
  });
  await flushPromises();
  await wrapper.find('tbody tr[data-row-key]').trigger('click');
  await flushPromises();
  expect(getArchiveDetail).toHaveBeenCalledWith('archived');
  return wrapper;
}

describe('archived execution results', () => {
  it('keeps unknown outcomes and counts visible in archived records', async () => {
    const wrapper = await showArchive([
      {
        sql: 'redis command',
        state: '已执行',
        affect_row: 99,
        execution_state: 'unknown',
        affected: 0,
        affected_known: false,
        affect_unit: 'key',
      },
    ]);
    const item = wrapper.find('.arch-item');
    expect(item.text()).toContain('结果未知');
    expect(item.text()).toContain('影响数量: 未知');
    expect(item.text()).not.toContain('99');
    expect(item.text()).not.toContain('已执行');
    expect(item.find('.ant-tag-green').exists()).toBe(false);
  });

  it('preserves historical MySQL counts and distinguishes partial completion', async () => {
    const wrapper = await showArchive([
      {
        sql: 'update example',
        state: '已执行',
        affect_row: 12,
        execution_state: '',
        affected: 0,
        affected_known: false,
        affect_unit: '',
      },
      {
        sql: 'mongo command',
        state: '已执行',
        execution_state: 'partial',
        affected: 3,
        affected_known: true,
        affect_unit: 'document',
      },
    ]);
    const items = wrapper.findAll('.arch-item');
    expect(items[0].text()).toContain('已执行');
    expect(items[0].text()).toContain('影响数量: 12');
    expect(items[1].text()).toContain('部分完成');
    expect(items[1].text()).toContain('3 个文档');
    expect(items[1].find('.ant-tag-orange').exists()).toBe(true);
  });

  it('shows archived manual review candidates as escaped read-only text', async () => {
    const plan =
      '{"mode":"manual_review","candidate":"<script>alert(1)</script>"}';
    const wrapper = await showArchive([], plan);
    const tab = wrapper
      .findAll('[role="tab"]')
      .find((item) => item.text().includes('恢复计划'));
    await tab!.trigger('click');
    await flushPromises();
    expect(wrapper.find('pre').text()).toBe(plan);
    expect(wrapper.find('script').exists()).toBe(false);
    expect(wrapper.text()).toContain('不保证事务性或并发安全恢复');
    expect(wrapper.text()).toContain('24 小时有效期仅供人工审核参考');
    expect(wrapper.text()).toContain('服务端未提供恢复执行审批 API');
  });
});
