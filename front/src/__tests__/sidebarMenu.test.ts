import { flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import { expect, it, vi } from 'vitest';
import i18n from '@/lang';
import Menu from '@/components/menu/menu.vue';
import router from '@/router';

vi.mock('@/router', () => ({ default: { push: vi.fn(async () => {}) } }));
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/home/workplace' }),
}));
vi.mock('@/store', () => ({
  useUserStore: () => ({ account: { token: 'fixture' } }),
  useMenuStore: () => ({ CHANGE_SELECTED: vi.fn() }),
}));
vi.mock('@/apis/access', () => ({
  getAccess: async () => ({
    data: { code: 1200, payload: { admin: true, roles: [] } },
  }),
}));
vi.mock('@/apis/assistant', () => ({
  activeAssistantSession: { value: '' },
  assistantIsAdmin: { value: false },
  getAssistantSources: async () => ({ is_admin: false }),
}));

it('starts with Home and navigates directly from the sidebar without a page finder', async () => {
  const w = mount(Menu, { global: { plugins: [Antd, i18n] } });
  try {
    await flushPromises();
    expect(w.find('input, [role=combobox]').exists()).toBe(false);
    expect(w.get('.ant-menu-item-selected').text()).toBe('首页');
    expect(w.text()).toContain('管理');
    const apply = w
      .findAll('.ant-menu-item')
      .find((item) => item.text() === '工单申请');
    await apply!.trigger('click');
    await flushPromises();
    expect(router.push).toHaveBeenCalledWith('/apply');
    expect(w.emitted('close')).toHaveLength(1);
  } finally {
    w.unmount();
  }
});
