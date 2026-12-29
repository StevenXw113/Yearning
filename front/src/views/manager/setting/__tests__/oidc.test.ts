import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import Antd from 'ant-design-vue';
import i18n from '@/lang';
import Provider from '../oidc.vue';
import {
  getOIDCProvider,
  saveOIDCProvider,
  type OIDCProviderState,
} from '@/apis/setting';

vi.mock('@/apis/setting', () => ({
  getOIDCProvider: vi.fn(),
  saveOIDCProvider: vi.fn(),
}));
enableAutoUnmount(afterEach);
const original: OIDCProviderState = {
  settings: {
    enable: false,
    auto_login: false,
    display_name: 'SSO',
    issuer: 'https://id.invalid',
    client_id: 'app',
    redirect_uri: 'https://127.0.0.1:8443/sso/callback',
    auth_method: 'client_secret_basic',
    scopes: 'openid profile email',
  },
  active: false,
  pending: false,
  lock: '',
  secret_configured: true,
  trusted_issuer: 'https://id.invalid',
};
const ok = (payload: unknown) => ({ data: { code: 1200, payload } }) as never;
const global = { plugins: [Antd, i18n], stubs: { PageHeader: true } };
async function render(overrides: Partial<OIDCProviderState> = {}) {
  vi.mocked(getOIDCProvider).mockResolvedValue(
    ok({ ...original, ...overrides }),
  );
  const w = mount(Provider, { attachTo: document.body, global });
  await flushPromises();
  return w;
}
beforeEach(() => {
  vi.resetAllMocks();
  i18n.global.locale.value = 'zh_CN';
});
describe('OIDC Provider', () => {
  it('derives all registration URLs and saves only the normalized public fields', async () => {
    const w = await render();
    expect(w.findAll('dd').map((d) => d.text())).toEqual(
      ['callback', 'signed-out', 'oidc-backchannel-logout'].map(
        (path) => `https://127.0.0.1:8443/sso/${path}`,
      ),
    );
    const settings = {
      ...original.settings,
      enable: true,
      auto_login: true,
      display_name: 'Edited',
    };
    vi.mocked(saveOIDCProvider).mockResolvedValue(
      ok({ ...original, settings, pending: true }),
    );
    await w.find('input').setValue(' Edited ');
    await w.findAll('[role=switch]')[1]!.trigger('click');
    await w.find('[role=switch]').trigger('click');
    await w.find('form').trigger('submit');
    await flushPromises();
    expect(saveOIDCProvider).toHaveBeenCalledWith(settings);
    expect(w.find('.oidc-heading').text()).toContain('等待重启');
    expect(w.find('.oidc-heading').text()).toContain('当前未启用');
  });
  it('permits disabled drafts but not activation without the server secret', async () => {
    const w = await render({ secret_configured: false });
    await w.find('[role=switch]').trigger('click');
    await w.find('form').trigger('submit');
    await flushPromises();
    expect(w.find('.oidc-feedback').text()).toContain('OIDC_CLIENT_SECRET');
    expect(saveOIDCProvider).not.toHaveBeenCalled();
    await w.find('[role=switch]').trigger('click');
    await w.find('input').setValue('Draft');
    const settings = { ...original.settings, display_name: 'Draft' };
    vi.mocked(saveOIDCProvider).mockResolvedValue(
      ok({ ...original, settings, secret_configured: false }),
    );
    await w.find('form').trigger('submit');
    await flushPromises();
    expect(saveOIDCProvider).toHaveBeenCalledWith(settings);
  });
  it('keeps the explicitly registered HTTPS port in all three URLs', async () => {
    const w = await render({
      settings: {
        ...original.settings,
        redirect_uri: 'https://127.0.0.1:443/sso/callback',
      },
    });
    expect(w.findAll('dd').map((d) => d.text())).toEqual(
      ['callback', 'signed-out', 'oidc-backchannel-logout'].map(
        (path) => `https://127.0.0.1:443/sso/${path}`,
      ),
    );
  });
  it.each(['/', '/api/sso/v1', '/.well-known/openid-configuration'])(
    'rejects non-issuer suffix %s before saving',
    async (suffix) => {
      const w = await render();
      await w.findAll('input')[1]!.setValue(original.settings.issuer + suffix);
      await w.find('form').trigger('submit');
      await flushPromises();
      expect(w.find('.oidc-feedback').text()).toContain('HTTPS Issuer');
      expect(saveOIDCProvider).not.toHaveBeenCalled();
    },
  );
  it('respects deployment management', async () => {
    const w = await render({ lock: 'deployment' });
    expect(w.find('input').attributes('disabled')).toBeDefined();
    expect(w.find('[type=submit]').exists()).toBe(false);
    expect(w.text()).toContain('OIDC_ENABLE');
  });
  it('allows retrying read failures and keeps edits when saving fails', async () => {
    vi.mocked(getOIDCProvider).mockRejectedValueOnce(new Error('offline'));
    const w = await render();
    await w.find('button').trigger('click');
    await flushPromises();
    await w.find('input').setValue('keep this');
    vi.mocked(saveOIDCProvider).mockRejectedValueOnce(new Error('offline'));
    await w.find('form').trigger('submit');
    await flushPromises();
    expect(w.find('.oidc-feedback').text()).toContain(
      i18n.global.t('setting.oidc.saveFailed'),
    );
    expect(w.find('input').element.value).toBe('keep this');
  });
});
