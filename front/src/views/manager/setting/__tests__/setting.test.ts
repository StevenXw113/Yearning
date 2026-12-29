import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import { createMemoryHistory, createRouter, RouterView } from 'vue-router';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import Setting from '../setting.vue';
import {
  getSettingInfo,
  getOIDCProvider,
  updateSettingInfo,
  deleteOrderRecords,
  testMessageHook,
} from '@/apis/setting';
vi.mock('@/apis/setting', () => ({
  getSettingInfo: vi.fn(),
  getOIDCProvider: vi.fn(),
  updateSettingInfo: vi.fn(),
  updateBrand: vi.fn(),
  saveOIDCProvider: vi.fn(),
  testMessageHook: vi.fn(),
  deleteOrderRecords: vi.fn(),
}));
enableAutoUnmount(afterEach);
const ok = (payload: unknown) => ({ data: { code: 1200, payload } }) as never;
beforeEach(() => {
  vi.resetAllMocks();
  i18n.global.locale.value = 'zh_CN';
  vi.mocked(getSettingInfo).mockResolvedValue(
    ok({
      message: {
        web_hook: '',
        key: '',
        password: '',
        mail: false,
        ding: false,
      },
      other: {
        idc: null,
        query: true,
        limit: 500,
        domain: '',
        production_audit_tags: null,
      },
    }),
  );
  vi.mocked(getOIDCProvider).mockRejectedValue(new Error('offline'));
});
async function render() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: Setting },
      { path: '/other', component: { template: '<div />' } },
    ],
  });
  await router.push('/');
  const w = mount(RouterView, {
    attachTo: document.body,
    global: { plugins: [Antd, i18n, router] },
  });
  await flushPromises();
  return { w, router };
}
describe('single-page platform settings', () => {
  it('shows all sections together and isolates an OIDC loading failure', async () => {
    const { w } = await render();
    expect(w.find('[role=tab]').exists()).toBe(false);
    expect(w.findAll('section h2').map((h) => h.text())).toEqual([
      '消息推送',
      '查询与变更',
      'OIDC Provider',
      '品牌设置',
      '工单清理',
    ]);
    expect(
      w
        .findAll('nav button[aria-controls]')
        .map((b) => b.attributes('aria-controls')),
    ).toEqual(w.findAll('.settings-section').map((s) => s.attributes('id')));
    expect(getOIDCProvider).toHaveBeenCalledTimes(1);
    expect(w.find('#settings-oidc').text()).toContain('重新加载');
    expect(w.find('#settings-brand input').exists()).toBe(true);
    expect(w.findAll('.cleanup-row .ant-btn-dangerous')).toHaveLength(2);
    expect(
      w
        .findAll('.cleanup-row .ant-btn-dangerous')
        .every((b) => b.attributes('disabled') !== undefined),
    ).toBe(true);
    expect(deleteOrderRecords).not.toHaveBeenCalled();
  });
  it('only sends the selected section and keeps edits elsewhere until discarded', async () => {
    const { w } = await render();
    const msg = w.find('#settings-message');
    const other = w.find('#settings-other');
    await msg.find('input').setValue('https://notify.invalid');
    await other.find('input[id$=domain]').setValue('https://platform.invalid');
    await w.find('#settings-brand input').setValue('New name');
    expect(w.findAll('.edit-mark')).toHaveLength(3);
    vi.mocked(updateSettingInfo).mockResolvedValue(ok(null));
    await msg.find('.form-actions button').trigger('click');
    await flushPromises();
    expect(updateSettingInfo).toHaveBeenCalledWith({
      message: expect.objectContaining({ web_hook: 'https://notify.invalid' }),
    });
    expect(w.findAll('.edit-mark')).toHaveLength(2);
    expect(
      other.find<HTMLInputElement>('input[id$=domain]').element.value,
    ).toBe('https://platform.invalid');
    await other.findAll('.form-actions button')[1].trigger('click');
    await flushPromises();
    expect(
      other.find<HTMLInputElement>('input[id$=domain]').element.value,
    ).toBe('');
    expect(w.findAll('.edit-mark')).toHaveLength(1);
    expect(testMessageHook).not.toHaveBeenCalled();
  });
  it('requires a complete date range and a separate confirmation for cleanup', async () => {
    const { w } = await render();
    const row = w.find('.cleanup-row');
    const picker = row.findComponent({ name: 'ARangePicker' });
    const remove = () => row.find('button.ant-btn-dangerous');
    const confirm = row.findComponent({ name: 'APopconfirm' });
    picker.vm.$emit('update:value', ['2026-01-31T00:00', '2026-01-01T00:00']);
    await flushPromises();
    expect(remove().attributes('disabled')).toBeDefined();
    picker.vm.$emit('update:value', ['2026-01-01T00:00', '2026-01-31T23:59']);
    await flushPromises();
    expect(remove().attributes('disabled')).toBeUndefined();
    expect(confirm.props('title')).toContain('2026-01-31 23:59');
    expect(deleteOrderRecords).not.toHaveBeenCalled();
    vi.mocked(deleteOrderRecords).mockResolvedValue(ok(null));
    confirm.vm.$emit('confirm');
    await flushPromises();
    expect(deleteOrderRecords).toHaveBeenCalledWith({
      date: ['2026-01-01 00:00', '2026-01-31 23:59'],
      tp: false,
    });
    expect(remove().attributes('disabled')).toBeDefined();
  });
  it('keeps failed edits and warns on navigation away', async () => {
    const { w, router } = await render();
    const section = w.find('#settings-other');
    await section.find('[role=switch]').trigger('click');
    expect(section.text()).toContain('查询工单将关闭');
    vi.mocked(updateSettingInfo).mockResolvedValue({
      data: { code: 5555, text: 'rejected' },
    } as never);
    await section.find('.form-actions button').trigger('click');
    await flushPromises();
    expect(updateSettingInfo).toHaveBeenCalledWith({
      other: expect.objectContaining({ query: false }),
    });
    expect(section.text()).toContain('rejected');
    const leave = vi.fn(() => false);
    vi.stubGlobal('confirm', leave);
    try {
      await router.push('/other');
      expect(leave).toHaveBeenCalledOnce();
      expect(router.currentRoute.value.path).toBe('/');
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
