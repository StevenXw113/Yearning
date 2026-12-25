import { afterEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import { getAccess } from '@/apis/access';
vi.mock('@/apis/access', () => ({
  getAccess: vi.fn(async () => ({
    data: {
      code: 1200,
      payload: { admin: false, roles: ['tester', 'developer'] },
    },
  })),
}));
import Apply from '../apply.vue';
import { querySourceList } from '@/apis/source';

vi.mock('@/apis/source', () => ({ querySourceList: vi.fn() }));
vi.mock('@/apis/db', () => ({
  loadDBTypes: async () => [],
  dbTypeDescriptor: () => undefined,
}));
vi.mock('@/components/listApp/queryApp.vue', () => ({
  default: { template: '<div/>' },
}));
vi.mock('vue-router', async (original) => ({
  ...(await original<typeof import('vue-router')>()),
  useRouter: () => ({ push: vi.fn() }),
}));
enableAutoUnmount(afterEach);

it.each([false, true])(
  'only shows a project entry for an eligible visible source (mixed=%s)',
  async (mixed) => {
    const sources = [
      { source_id: 'test', source: 'Test', batch_allowed: false },
    ];
    if (mixed)
      sources.push({
        source_id: 'prod',
        source: 'Production',
        batch_allowed: true,
      });
    vi.mocked(querySourceList).mockImplementation(
      async (type) =>
        ({
          data: {
            code: 1200,
            payload: type === 'change' ? sources : { query: 0 },
          },
        }) as any,
    );
    const push = vi.fn();
    const w = mount(Apply, {
      global: {
        plugins: [createPinia(), Antd, i18n],
        mocks: { $router: { push } },
        stubs: { RouterLink: { template: '<a><slot/></a>' } },
      },
    });
    await flushPromises();
    expect(w.text().includes('项目工单')).toBe(mixed);
    expect(w.text()).not.toContain('免审');
    const select = w.findComponent({ name: 'ASelect' });
    select.vm.$emit('change', 'test');
    await flushPromises();
    expect(w.text()).not.toContain('项目工单');
    if (mixed) {
      select.vm.$emit('change', 'prod');
      await flushPromises();
      const project = w.get('.source-toolbar .project-action button');
      expect(project.text()).toContain('新建项目工单');
      expect(w.get('.project-action').text()).toBe(project.text());
      expect(project.attributes('aria-describedby')).toBeUndefined();
      await project.trigger('click');
      expect(push).toHaveBeenCalledWith('/apply/batch');
      select.vm.$emit('change', '');
      await flushPromises();
      expect(w.findAll('.source-card')).toHaveLength(2);
      expect(w.find('.project-action').exists()).toBe(true);
      const tabs = w.findAll('[role="tab"]');
      await tabs[1].trigger('click');
      await flushPromises();
      expect(w.find('.project-action').exists()).toBe(false);
      await tabs[0].trigger('click');
      await flushPromises();
      expect(w.find('.project-action').exists()).toBe(true);
      expect(push).toHaveBeenCalledOnce();
    }
  },
);

it('offers only query to a default tester', async () => {
  vi.mocked(getAccess).mockResolvedValueOnce({
    data: { code: 1200, payload: { admin: false, roles: ['tester'] } },
  } as any);
  const w = mount(Apply, {
    global: {
      plugins: [createPinia(), Antd, i18n],
      stubs: { RouterLink: true },
    },
  });
  await flushPromises();
  expect(w.findAll('[role="tab"]')).toHaveLength(1);
  expect(w.text()).toContain('查询');
  expect(w.find('.project-action').exists()).toBe(false);
});
