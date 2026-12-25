import { afterEach, expect, it, vi } from 'vitest';
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import Antd from 'ant-design-vue';
import {
  activeAssistantSession,
  createSession,
  getAssistantMetadata,
  getAssistantSources,
  type AssistantSource,
  sendAssistantTurn,
} from '@/apis/assistant';
import Assistant from '../assistant.vue';
import { optimizationIssue } from '../optimizationCheck';

vi.mock('@/apis/assistant', async () => {
  const { ref } = await import('vue');
  return {
    activeAssistantSession: ref(''),
    getAssistantSources: vi.fn(async () => ({ sources: [] })),
    getAssistantMetadata: vi.fn(),
    listSessions: async () => [],
    createSession: vi.fn(async () => ({ id: 'first' })),
    sendAssistantTurn: vi.fn(),
    getSession: async () => ({
      messages: [
        {
          id: 1,
          role: 'assistant',
          result: {
            answer: '请查看工单申请',
            citations: [
              { title: '旧链接', path: '/removed' },
              { title: '工单申请', path: '/apply/list' },
            ],
          },
        },
      ],
      drafts: [],
    }),
  };
});

enableAutoUnmount(afterEach);
afterEach(() => {
  activeAssistantSession.value = '';
  vi.clearAllMocks();
});
async function render() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/apply/list', component: { render: () => null } }],
  });
  await router.push('/apply/list');
  const wrapper = mount(Assistant, {
    props: { expanded: false },
    global: { plugins: [Antd, router] },
  });
  await flushPromises();
  return wrapper;
}
it('fills a suggestion without sending and keeps separate task inputs', async () => {
  const wrapper = await render();
  const prompt = wrapper.get('.assistant-composer textarea');
  const tabs = wrapper.findAll('.task-tabs button');
  const question = wrapper.get('.suggestion');
  await question.trigger('click');
  await tabs[1].trigger('click');
  expect((prompt.element as HTMLTextAreaElement).value).toBe('');
  await prompt.setValue('SELECT id FROM orders');
  await tabs[0].trigger('click');
  expect((prompt.element as HTMLTextAreaElement).value).toBe(question.text());
  await prompt.trigger('keydown', { key: 'Enter', isComposing: true });
  expect(createSession).not.toHaveBeenCalled();
  await tabs[1].trigger('click');
  expect((prompt.element as HTMLTextAreaElement).value).toBe(
    'SELECT id FROM orders',
  );
});
it('keeps live references and starts a new conversation without consuming a session', async () => {
  const wrapper = await render();
  await wrapper.get('.suggestion').trigger('click');
  await wrapper.get('form').trigger('submit');
  await flushPromises();
  expect(sendAssistantTurn).toHaveBeenCalledTimes(1);
  expect(wrapper.findAll('.citations a').map((link) => link.text())).toEqual([
    '工单申请',
  ]);
  await wrapper.get('.new-chat').trigger('click');
  expect(activeAssistantSession.value).toBe('');
  expect(createSession).toHaveBeenCalledTimes(1);
  expect(wrapper.find('.assistant-message').exists()).toBe(false);
});

const source: AssistantSource = {
  source_id: 'mysql-dev',
  source: 'MySQL',
  kind: 'mysql',
  db_type: 0,
  can_dml: true,
  can_ddl: false,
  can_query: true,
  supported: true,
};
const insert = 'INSERT INTO `sys_menu` (menu_id) VALUES (1)';
it('distinguishes missing DML, a different schema and a non-visible target without guessing complex SQL', () => {
  expect(
    optimizationIssue(insert, { ...source, can_dml: false }, 'app', []),
  ).toContain('DML');
  expect(
    optimizationIssue(
      'insert into `other`.`sys_menu` (id) values(1)',
      source,
      'app',
      [],
    ),
  ).toContain('other');
  expect(optimizationIssue(insert, source, 'app', ['SYS_MENU'])).toContain(
    'sys_menu',
  );
  expect(optimizationIssue(insert, source, 'app', ['sys_menu'])).toBe('');
  expect(
    optimizationIssue('UPDATE sys_menu SET id=1 WHERE id=2', source, 'app', []),
  ).toContain('sys_menu');
  expect(
    optimizationIssue('delete from app.sys_menu where id=2', source, 'app', []),
  ).toContain('sys_menu');
  expect(
    optimizationIssue("SELECT 'DELETE FROM orders'", source, 'app', []),
  ).toBe('');
  expect(
    optimizationIssue(insert, { ...source, kind: 'postgres' }, 'app', []),
  ).toBe('');
  expect(optimizationIssue(insert, source, 'app', undefined)).toBe('');
});
it('checks visible tables before spending a turn, preserves the SQL and never resends on refresh', async () => {
  const sources = { sources: [source], dialects: ['mysql'], is_admin: false };
  vi.mocked(getAssistantSources)
    .mockResolvedValueOnce(sources)
    .mockResolvedValueOnce(sources);
  vi.mocked(getAssistantMetadata)
    .mockResolvedValueOnce({ databases: ['app'] })
    .mockResolvedValueOnce({ tables: [] })
    .mockResolvedValueOnce({ tables: ['sys_menu'] });
  const wrapper = await render();
  await wrapper.findAll('.task-tabs button')[1].trigger('click');
  const [picker, db] = wrapper.findAllComponents({ name: 'ASelect' });
  picker.vm.$emit('change', source.source_id);
  await flushPromises();
  db.vm.$emit('change', 'app');
  await flushPromises();
  const input = wrapper.get('.assistant-composer textarea');
  await input.setValue(insert);
  expect(wrapper.get('.optimization-warning').text()).toContain('sys_menu');
  await wrapper.get('form').trigger('submit');
  expect(createSession).not.toHaveBeenCalled();
  await wrapper.get('.optimization-warning button').trigger('click');
  await flushPromises();
  expect(wrapper.find('.optimization-warning').exists()).toBe(false);
  expect((input.element as HTMLTextAreaElement).value).toBe(insert);
  expect(sendAssistantTurn).not.toHaveBeenCalled();
  await wrapper.get('form').trigger('submit');
  await flushPromises();
  expect(sendAssistantTurn).toHaveBeenCalledTimes(1);
});
