import { mount, flushPromises } from '@vue/test-utils';
import { it, expect, vi } from 'vitest';
import Antd from 'ant-design-vue';
import LocalPassword from '@/views/home/LocalPassword.vue';
import LoginForm from '@/views/login/login-form.vue';
import {
  getLoginState,
  getLoginSession,
  localAdminLogin,
  changeLocalPassword,
} from '@/apis/loginApi';
const mocks = vi.hoisted(() => ({
  query: {} as Record<string, string>,
  store: vi.fn(),
  clear: vi.fn(),
  replace: vi.fn(),
}));
vi.mock('@/apis/loginApi', () => ({
  getLoginState: vi.fn(),
  localAdminLogin: vi.fn(),
  changeLocalPassword: vi.fn(),
  getLoginSession: vi.fn(),
}));
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (k: string) => k }) }));
vi.mock('vue-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-router')>()),
  useRouter: () => ({ replace: mocks.replace }),
  useRoute: () => ({ query: mocks.query }),
}));
vi.mock('@/router', () => ({
  default: {
    replace: mocks.replace,
    resolve: (path: string) => ({ path, matched: [{}] }),
  },
}));
vi.mock('@/store', () => ({
  useUserStore: () => ({ USER_STORE: mocks.store, clearSession: mocks.clear }),
  useMenuStore: () => ({ CHANGE_SELECTED: vi.fn() }),
}));
vi.mock('@/config/antdApp', () => ({
  antdFeedback: { notification: { success: vi.fn() } },
}));
const global = { plugins: [Antd] };
it('does not offer a local login without explicit configuration', async () => {
  mocks.query = {};
  vi.mocked(getLoginState, { partial: true }).mockResolvedValueOnce({
    data: { code: 1200, payload: { enabled: false } },
  });
  const w = mount(LoginForm, { global });
  try {
    await flushPromises();
    expect(w.text()).toContain('尚未启用');
    expect(w.find('input').exists()).toBe(false);
    expect(getLoginSession).not.toHaveBeenCalled();
  } finally {
    w.unmount();
  }
});
it('redeems the SSO callback once and returns to the requested internal route', async () => {
  mocks.query = { ssoLogin: '1' };
  vi.mocked(getLoginState, { partial: true }).mockResolvedValueOnce({
    data: { code: 1200, payload: { enabled: true } },
  });
  vi.mocked(getLoginSession, { partial: true }).mockResolvedValueOnce({
    data: {
      code: 1200,
      payload: {
        returnTo: '/apply/list',
        token: 'sso.fixture',
        user: 'member',
      },
    },
  });
  const w = mount(LoginForm, { global });
  try {
    await flushPromises();
    expect(w.text()).toContain('企业统一登录');
    expect(w.find('p').exists()).toBe(false);
    expect(getLoginSession).toHaveBeenCalledOnce();
    expect(mocks.store).toHaveBeenCalledWith({
      token: 'sso.fixture',
      user: 'member',
    });
    expect(mocks.replace).toHaveBeenLastCalledWith('/apply/list');
  } finally {
    w.unmount();
  }
});

it('supports a dedicated local login without an enterprise provider and clears the password', async () => {
  mocks.query = { returnTo: '//other.site' };
  vi.mocked(getLoginState, { partial: true }).mockResolvedValueOnce({
    data: { code: 1200, payload: { enabled: false, localAdminEnabled: true } },
  });
  vi.mocked(localAdminLogin, { partial: true })
    .mockRejectedValueOnce({ response: { status: 429 } })
    .mockResolvedValueOnce({
      data: {
        code: 1200,
        payload: { user: 'local_admin', token: 'local.fixture' },
      },
    });
  const w = mount(LoginForm, { global });
  try {
    await flushPromises();
    expect(w.find('p').exists()).toBe(false);
    expect(w.get('label[for=local-user]').text()).toBe('管理员账号');
    expect(w.get('label[for=local-password]').text()).toBe('密码');
    const submit = w.get('button[type=submit]');
    expect(submit.text()).toBe('common.signin');
    expect(submit.attributes('disabled')).toBeDefined();
    expect(w.get('input#local-user').element).toHaveProperty(
      'value',
      'local_admin',
    );
    const input = w.get('input[type=password]');
    await input.setValue('fixture');
    expect(submit.attributes('disabled')).toBeUndefined();
    await w.get('form').trigger('submit');
    await flushPromises();
    expect(w.text()).toContain('一分钟后重试');
    expect(input.element).toHaveProperty('value', '');
    expect(localAdminLogin).toHaveBeenCalledWith('local_admin', 'fixture');
    await input.setValue('fixture');
    await w.get('form').trigger('submit');
    await flushPromises();
    expect(mocks.store).toHaveBeenLastCalledWith({
      user: 'local_admin',
      token: 'local.fixture',
    });
    expect(mocks.replace).toHaveBeenLastCalledWith('/home');
  } finally {
    w.unmount();
  }
});
it('prefers enterprise SSO and only opens the local form on request', async () => {
  mocks.query = {};
  vi.mocked(getLoginState, { partial: true }).mockResolvedValueOnce({
    data: { code: 1200, payload: { enabled: true, localAdminEnabled: true } },
  });
  const w = mount(LoginForm, { global });
  try {
    await flushPromises();
    expect(w.find('input').exists()).toBe(false);
    await w.get('.ant-btn-link').trigger('click');
    expect(w.get('#local-password').attributes('type')).toBe('password');
    await w.get('.ant-btn-link').trigger('click');
    expect(w.find('input').exists()).toBe(false);
  } finally {
    w.unmount();
  }
});

it('requires matching new passwords and signs out on credential change', async () => {
  vi.mocked(changeLocalPassword, { partial: true }).mockResolvedValueOnce({
    data: { code: 1200 },
  });
  const w = mount(LocalPassword, {
    global: {
      plugins: [Antd],
      stubs: { AModal: { template: '<section><slot /></section>' } },
    },
  });
  try {
    await w.get('#current-password').setValue('fixture');
    await w.get('#new-password').setValue('example for testing');
    await w.get('form').trigger('submit');
    expect(w.text()).toContain('两次输入的新密码不一致');
    expect(changeLocalPassword).not.toHaveBeenCalled();
    await w.get('#confirm-password').setValue('example for testing');
    await w.get('form').trigger('submit');
    await flushPromises();
    expect(changeLocalPassword).toHaveBeenCalledOnce();
    expect(mocks.clear).toHaveBeenCalledOnce();
    expect(mocks.replace).toHaveBeenLastCalledWith('/login');
  } finally {
    w.unmount();
  }
});

it.each([
  {
    name: 'protected link',
    query: { auto_sign_in: 'true', returnTo: '/apply/list?q=a&b=2' },
    enabled: true,
    redirect: true,
  },
  {
    name: 'disabled automatic sign-in',
    query: { auto_sign_in: 'true' },
    enabled: false,
  },
  { name: 'manual login', query: { auto_sign_in: 'false' }, enabled: true },
  { name: 'signed out', query: {}, enabled: true },
  { name: 'expired session', query: { returnTo: '/home' }, enabled: true },
  {
    name: 'denied callback',
    query: { auto_sign_in: 'true', ssoError: 'denied' },
    enabled: true,
  },
  {
    name: 'expired callback',
    query: { auto_sign_in: 'true', ssoLogin: '1' },
    enabled: true,
  },
])(
  'handles OIDC automatic sign-in: $name',
  async ({ query, enabled, redirect }) => {
    mocks.query = { ...query } as Record<string, string>;
    const navigate = vi
      .spyOn(window.location, 'replace')
      .mockImplementation(() => undefined);
    vi.mocked(getLoginState, { partial: true }).mockResolvedValueOnce({
      data: {
        code: 1200,
        payload: { enabled: true, autoLogin: enabled, localAdminEnabled: true },
      },
    });
    if (query.ssoLogin)
      vi.mocked(getLoginSession, { partial: true }).mockResolvedValueOnce({
        data: { code: 1400 },
      });
    const w = mount(LoginForm, { global });
    try {
      await flushPromises();
      if (redirect) {
        expect(navigate).toHaveBeenCalledOnce();
        expect(navigate).toHaveBeenCalledWith(
          '/sso/login?returnTo=%2Fapply%2Flist%3Fq%3Da%26b%3D2',
        );
      } else {
        expect(navigate).not.toHaveBeenCalled();
        if (query.ssoError)
          expect(w.text()).toContain('common.login.ssoDenied');
        if (query.ssoLogin)
          expect(w.text()).toContain('common.login.ssoExpired');
        await w.find('button.ant-btn-link').trigger('click');
        expect(w.find('#local-user').exists()).toBe(true);
      }
    } finally {
      w.unmount();
      navigate.mockRestore();
    }
  },
);
