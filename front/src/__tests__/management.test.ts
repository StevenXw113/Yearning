import { beforeEach, describe, expect, it, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import Antd, { Input, Select } from 'ant-design-vue';
import { request } from '@/config/request';
import { availableFlows, isProductionFlow, type RespTPLs } from '@/apis/flow';
import FlowModal from '../views/manager/flow/flowModal.vue';
import UserTable from '../views/manager/user/userTable.vue';

vi.mock('@/config/request', () => ({
  COMMON_URI: '/api/v2',
  request: { put: vi.fn(), get: vi.fn(), post: vi.fn() },
}));
vi.mock('@/store', () => ({
  useUserStore: () => ({ account: { user: 'admin' } }),
}));
const global = {
  plugins: [Antd],
  stubs: {
    AccountRoles: true,
    ChangePassword: true,
    AModal: {
      props: { open: Boolean },
      template: `<aside v-if="open"><slot/><button class="ok" @click="$emit('ok')">OK</button><button class="cancel" @click="$emit('cancel')">Cancel</button></aside>`,
    },
  },
};
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(request.get).mockResolvedValue({
    data: { code: 1200, payload: [] },
  });
});
const single: RespTPLs = {
  id: 1,
  version: 2,
  preset: 'general-single',
  draft: false,
  bindings: 0,
  production_bound: false,
  source: '单级',
  steps: [
    { desc: '提交', type: -1, auditor: [] },
    { desc: '审核', type: 1, auditor: ['amy'] },
  ],
};
describe('workflow management', () => {
  it('only offers configured flows for the target environment', () => {
    const production = {
      ...single,
      id: 2,
      preset: 'production-standard',
      production: true,
    };
    const rows = [single, production, { ...single, id: 3, draft: true }];
    expect(availableFlows(rows, true)).toEqual([production]);
    expect(availableFlows(rows, false)).toEqual([single]);
    expect(isProductionFlow({ environment_tag: '  LIVE ' }, ['live'])).toBe(
      true,
    );
    expect(isProductionFlow({ environment_tag: 'test' }, [])).toBe(false);
  });
  it('edits a copy, keeps failed changes open and includes the original revision', async () => {
    const w = mount(FlowModal, { global });
    try {
      await w.vm.open(single);
      await flushPromises();
      w.findComponent(Input).vm.$emit('update:value', '新名称');
      await w
        .findAll('button')
        .find((b) => b.text().includes('添加审批节点'))!
        .trigger('click');
      expect(single.steps).toHaveLength(2);
      expect(single.source).toBe('单级');
      vi.mocked(request.post)
        .mockResolvedValueOnce({ data: { code: 5555 } })
        .mockResolvedValueOnce({ data: { code: 1200 } });
      await w.get('.ok').trigger('click');
      await flushPromises();
      expect(w.emitted('success')).toBeUndefined();
      expect(request.post).toHaveBeenCalledWith(
        '/api/v2/manage/tpl',
        expect.objectContaining({
          source: '新名称',
          id: 1,
          version: 2,
          steps: expect.arrayContaining([expect.objectContaining({ type: 0 })]),
        }),
      );
      await w.get('.ok').trigger('click');
      await flushPromises();
      expect(w.emitted('success')).toHaveLength(1);
      expect(w.find('aside').exists()).toBe(false);
    } finally {
      w.unmount();
    }
  });
  it('allows an optional role-scoped reviewer list on production approvals', async () => {
    vi.mocked(request.get).mockResolvedValueOnce({
      data: { code: 1200, payload: [{ username: 'amy' }] },
    });
    const w = mount(FlowModal, { global });
    try {
      await w.vm.open({ ...single, production: true });
      await flushPromises();
      expect(w.text()).toContain('系统管理员');
      expect(w.findAllComponents(Select)).toHaveLength(1);
      const select = w.findComponent(Select);
      expect(select.props('options')).toEqual([{ value: 'amy', label: 'amy' }]);
      select.vm.$emit('update:value', []);
      await flushPromises();
      vi.mocked(request.post).mockResolvedValueOnce({ data: { code: 1200 } });
      await w.get('.ok').trigger('click');
      await flushPromises();
      expect(request.post).toHaveBeenCalledWith(
        '/api/v2/manage/tpl',
        expect.objectContaining({
          steps: expect.arrayContaining([
            { type: 1, desc: '审核', auditor: [] },
          ]),
        }),
      );
      expect(single.steps[1].auditor).toEqual(['amy']);
    } finally {
      w.unmount();
    }
  });
  it('copies production without modifying the active template', async () => {
    const w = mount(FlowModal, { global });
    try {
      await w.vm.open({ ...single, production: true }, true);
      await flushPromises();
      expect(w.text()).not.toContain('添加审批节点');
      vi.mocked(request.post).mockResolvedValueOnce({ data: { code: 1200 } });
      await w.get('.ok').trigger('click');
      await flushPromises();
      expect(request.post).toHaveBeenCalledWith(
        '/api/v2/manage/tpl',
        expect.objectContaining({ id: 0, version: 0, production: true }),
      );
    } finally {
      w.unmount();
    }
  });
});
describe('user directory', () => {
  it('shows SSO, roles, filters server-side and keeps SSO data read only', async () => {
    vi.mocked(request.put).mockResolvedValue({
      data: {
        code: 1200,
        payload: {
          page: 1,
          counts: { all: 1, active: 1, disabled: 0 },
          data: [
            {
              id: 1,
              username: 'amy',
              real_name: '小陈',
              roles: ['tester', 'developer'],
              login_name: 'amy',
              sso_user_id: '42',
            },
          ],
        },
      },
    });
    const w = mount(UserTable, { global });
    try {
      await flushPromises();
      const row = w.get('article');
      for (const text of ['SSO', '开发', '测试', '设置角色'])
        expect(row.text()).toContain(text);
      expect(row.find('[aria-label*="更多操作"]').exists()).toBe(false);
      await w
        .findAll('.view-tabs button')
        .find((b) => b.text().includes('已启用'))!
        .trigger('click');
      await flushPromises();
      expect(request.put).toHaveBeenLastCalledWith(
        '/api/v2/manage/members',
        expect.objectContaining({
          current: 1,
          expr: expect.objectContaining({ status: 'active' }),
        }),
      );
      expect(row.text()).not.toContain('编辑');
      expect(row.text()).not.toContain('重置密码');
      expect(row.text()).toContain('授权记录');
      expect(row.text()).toContain('小陈');
      expect(request.post).not.toHaveBeenCalled();
    } finally {
      w.unmount();
    }
  });

  const directory = {
    data: {
      code: 1200,
      payload: {
        page: 1,
        counts: { all: 1, active: 1, disabled: 0 },
        data: [
          {
            id: 5,
            username: 'admin',
            real_name: '管理员',
            roles: ['tester', 'system_admin'],
          },
        ],
      },
    },
  };
  it('hides only the implicit tester badge for the local administrator', async () => {
    const member = {
      ...directory.data.payload.data[0],
      username: 'local_admin',
      login_name: 'local_admin',
      real_name: '本地管理员',
      roles: ['tester', 'system_admin'],
    };
    vi.mocked(request.put).mockResolvedValue({
      data: {
        code: 1200,
        payload: { ...directory.data.payload, data: [member] },
      },
    });
    const w = mount(UserTable, { global });
    try {
      await flushPromises();
      expect(w.get('.name strong').text()).toBe('本地管理员');
      expect(w.get('.avatar').text()).toBe('本');
      expect(w.get('.identity small').text()).toBe('local_admin');
      expect(w.get('.chips').text()).toBe('系统管理员');
      expect(w.get('.actions').text()).not.toContain('设置角色');
      expect(member.roles).toEqual(['tester', 'system_admin']);
    } finally {
      w.unmount();
    }
  });
  it('keeps the current account out of grant actions and exposes all roles without hover', async () => {
    vi.mocked(request.put).mockResolvedValue(directory);
    const w = mount(UserTable, { global });
    try {
      await flushPromises();
      expect(w.get('.identity').text()).toContain('当前账号');
      expect(w.get('.chips').text()).toContain('测试');
      expect(w.get('.rights').text()).toContain('系统管理员');
      expect(w.get('.rights').text()).toContain('平台全部权限');
      expect(w.get('.actions').text()).not.toContain('设置角色');
    } finally {
      w.unmount();
    }
  });
  it('recovers the directory on refresh and never shows a failed fetch as a zero count', async () => {
    vi.mocked(request.put)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue(directory);
    const w = mount(UserTable, { global });
    try {
      await flushPromises();
      expect(w.text()).toContain('成员列表加载失败');
      expect(w.find('footer').exists()).toBe(false);
      await w.get('.reload').trigger('click');
      await flushPromises();
      expect(request.get).not.toHaveBeenCalled();
      expect(w.find('.ant-alert').exists()).toBe(false);
      expect(w.text()).toContain('共 1 位成员');
    } finally {
      w.unmount();
    }
  });
  it('ignores stale requests while typing and cancels the pending search on reset', async () => {
    let resolveFirst!: (v: typeof directory) => void;
    vi.mocked(request.put)
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveFirst = resolve;
          }),
      )
      .mockResolvedValue(directory);
    const w = mount(UserTable, { global });
    try {
      const input = w.get('.tools input');
      await input.setValue(' 李 ');
      resolveFirst(directory);
      await flushPromises();
      expect(w.find('article').exists()).toBe(false);
      await w.get('form').trigger('submit');
      await flushPromises();
      expect(request.put).toHaveBeenLastCalledWith(
        '/api/v2/manage/members',
        expect.objectContaining({
          current: 1,
          expr: expect.objectContaining({ keyword: '李' }),
        }),
      );
      await input.setValue('王');
      await w.get('.reset').trigger('click');
      await flushPromises();
      expect(request.put).toHaveBeenLastCalledWith(
        '/api/v2/manage/members',
        expect.objectContaining({
          current: 1,
          expr: expect.objectContaining({ keyword: '', status: 'all' }),
        }),
      );
      expect(w.find('.reset').exists()).toBe(false);
    } finally {
      w.unmount();
    }
  });
});
