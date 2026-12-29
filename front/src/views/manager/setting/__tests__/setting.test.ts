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
  previewOrderCleanup,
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
  previewOrderCleanup: vi.fn(),
}));
enableAutoUnmount(afterEach);
const ok = (payload: unknown) => ({ data: { code: 1200, payload } }) as never;
beforeEach(() => {
  vi.resetAllMocks();
  i18n.global.locale.value = 'zh_CN';
  vi.mocked(getSettingInfo).mockResolvedValue(
    ok({
      message: {
        web_hook: 'https://saved.invalid/hook',
        key: '',
        password: '',
        host: 'smtp.example.invalid',
        port: 465,
        ssl: true,
        user: 'sender@example.invalid',
        to_user: 'saved@example.invalid',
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
  it('tests saved settings independently and waits for a provider response', async () => {
    const { w } = await render();
    const section = w.get('#settings-message');
    const [saved, draft] = section.findAll('.channel-actions button');
    expect(draft.attributes('disabled')).toBeDefined();
    await section.get('input[id$=web_hook]').setValue('https://draft.invalid');
    expect(draft.attributes('disabled')).toBeUndefined();
    let complete!: () => void;
    vi.mocked(testMessageHook).mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          complete = () =>
            resolve({
              data: {
                code: 1200,
                payload: { state: 'accepted' },
                text: 'Webhook 服务已接受测试消息',
              },
            } as never);
        }),
    );
    await saved.trigger('click');
    expect(testMessageHook).toHaveBeenCalledWith('ding', { mode: 'saved' });
    expect(section.find('.ant-alert-success').exists()).toBe(false);
    expect(draft.attributes('disabled')).toBeDefined();
    expect(
      section.get('.form-actions button').attributes('disabled'),
    ).toBeDefined();
    complete();
    await flushPromises();
    expect(section.get('.ant-alert-success').text()).toContain(
      '测试已保存配置 · Webhook 服务已接受',
    );
    vi.mocked(testMessageHook).mockResolvedValueOnce({
      data: {
        code: 1200,
        payload: { state: 'queued' },
        text: '消息已排队',
      },
    } as never);
    await draft.trigger('click');
    await flushPromises();
    expect(testMessageHook).toHaveBeenLastCalledWith('ding', {
      mode: 'draft',
      message: { web_hook: 'https://draft.invalid', key: '' },
    });
    expect(section.get('.ant-alert-info').text()).toContain(
      '测试草稿 · 消息已排队',
    );
    expect(section.find('.ant-alert-success').exists()).toBe(false);
    expect(updateSettingInfo).not.toHaveBeenCalled();
  });
  it('tests only the selected email draft, showing rejection and network errors', async () => {
    const { w } = await render();
    const section = w.get('#settings-message');
    const [saved, draft] = section.findAll(
      '.channel.mail .channel-actions button',
    );
    await section.get('input[id$=to_user]').setValue('new@example.invalid');
    vi.mocked(testMessageHook)
      .mockResolvedValueOnce({
        data: {
          code: 5555,
          text: '通知测试失败',
        },
      } as never)
      .mockRejectedValueOnce(new Error('offline'));
    await draft.trigger('click');
    await flushPromises();
    expect(testMessageHook).toHaveBeenCalledWith('mail', {
      mode: 'draft',
      message: {
        host: 'smtp.example.invalid',
        port: 465,
        ssl: true,
        user: 'sender@example.invalid',
        password: '',
        to_user: 'new@example.invalid',
      },
    });
    expect(section.get('.ant-alert-error').text()).toContain('通知测试失败');
    await section.get('input[id$=to_user]').setValue('another@example.invalid');
    expect(section.find('.ant-alert-error').exists()).toBe(false);
    await saved.trigger('click');
    await flushPromises();
    expect(testMessageHook).toHaveBeenLastCalledWith('mail', { mode: 'saved' });
    expect(section.get('.ant-alert-error').text()).toContain('未收到测试结果');
    expect(saved.attributes('disabled')).toBeUndefined();
    expect(updateSettingInfo).not.toHaveBeenCalled();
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
    vi.mocked(previewOrderCleanup)
      .mockResolvedValueOnce(ok({ matched: 0, skipped: 5 }))
      .mockResolvedValueOnce(ok({ matched: 3, skipped: 2 }));
    confirm.vm.$emit('openChange', true);
    await flushPromises();
    expect(confirm.props('okButtonProps').disabled).toBe(true);
    confirm.vm.$emit('confirm');
    expect(deleteOrderRecords).not.toHaveBeenCalled();
    confirm.vm.$emit('openChange', true);
    await flushPromises();
    expect(confirm.props('title')).toContain('预计删除 3 条，跳过 2 条');
    expect(confirm.props('okButtonProps').disabled).toBe(false);
    vi.mocked(deleteOrderRecords).mockResolvedValue(
      ok({ matched: 2, skipped: 3 }),
    );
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
