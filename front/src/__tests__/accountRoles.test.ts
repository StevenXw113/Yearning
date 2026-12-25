import { expect, it, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import Antd, { CheckboxGroup, Modal } from 'ant-design-vue';
import AccountRoles from '@/views/manager/user/AccountRoles.vue';
import { request } from '@/config/request';
import { roleCatalog } from '@/apis/access';
vi.mock('@/config/request', () => ({
  COMMON_URI: '/api/v2',
  request: { get: vi.fn(), post: vi.fn() },
}));
const global = {
  plugins: [Antd],
  stubs: {
    ADrawer: {
      props: ['open'],
      template: '<aside v-if="open"><slot/><slot name="footer"/></aside>',
    },
  },
};
it('keeps tester checked and saves only fixed roles, state and revision', async () => {
  const payload = {
    username: 'amy',
    roles: ['tester'],
    version: 8,
    disabled: false,
  };
  vi.mocked(request.get).mockResolvedValueOnce({
    data: { code: 1200, payload },
  });
  vi.mocked(request.post)
    .mockResolvedValueOnce({ data: { code: 5555, text: '版本冲突' } })
    .mockResolvedValueOnce({ data: { code: 1200 } });
  const w = mount(AccountRoles, { global });
  try {
    await w.vm.open('amy');
    await flushPromises();
    expect(roleCatalog.map((r) => r.label)).toEqual([
      '测试',
      '开发',
      '审批',
      '审计',
      '系统管理员',
    ]);
    const boxes = w.findAll('input[type="checkbox"]');
    expect(boxes).toHaveLength(5);
    expect(boxes[0].element).toMatchObject({ checked: true, disabled: true });
    w.findComponent(CheckboxGroup).vm.$emit('update:value', [
      'tester',
      'approver',
      'developer',
    ]);
    await flushPromises();
    await w.get('textarea').setValue('项目需要');
    const save = w
      .findAll('button')
      .find((b) => b.text().includes('保存设置'))!;
    await save.trigger('click');
    await flushPromises();
    expect(request.post).toHaveBeenCalledWith('/api/v2/manage/bindings', {
      ...payload,
      reason: '项目需要',
      roles: ['tester', 'approver', 'developer'],
    });
    expect(w.text()).toContain('版本冲突');
    expect(w.emitted('changed')).toBeUndefined();
    await save.trigger('click');
    await flushPromises();
    expect(w.emitted('changed')).toHaveLength(1);
  } finally {
    w.unmount();
  }
});

it('requires a reason and explicit confirmation to grant platform administration', async () => {
  vi.clearAllMocks();
  const confirm = vi
    .spyOn(Modal, 'confirm')
    .mockReturnValue({ destroy: vi.fn(), update: vi.fn() });
  vi.mocked(request.get).mockResolvedValueOnce({
    data: {
      code: 1200,
      payload: {
        username: 'member',
        roles: ['tester'],
        version: 1,
        disabled: false,
      },
    },
  });
  vi.mocked(request.post).mockResolvedValueOnce({ data: { code: 1200 } });
  const w = mount(AccountRoles, { global });
  try {
    await w.vm.open('member', '王五');
    await flushPromises();
    w.findComponent(CheckboxGroup).vm.$emit('update:value', [
      'tester',
      'system_admin',
    ]);
    await flushPromises();
    const save = w
      .findAll('button')
      .find((b) => b.text().includes('保存设置'))!;
    expect(save.attributes('disabled')).toBeDefined();
    expect(w.text()).toContain('新增系统管理员');
    await w.get('textarea').setValue('管理员交接');
    await save.trigger('click');
    expect(confirm).toHaveBeenCalledOnce();
    expect(request.post).not.toHaveBeenCalled();
    await confirm.mock.calls[0][0].onOk?.();
    expect(request.post).toHaveBeenCalledOnce();
  } finally {
    w.unmount();
    confirm.mockRestore();
  }
});
