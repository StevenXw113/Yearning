import { afterEach, describe, expect, it } from 'vitest';
import { defineComponent, h, ref } from 'vue';
import { enableAutoUnmount, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import Antd, { App, Select } from 'ant-design-vue';
import i18n from '@/lang';
import { useUserStore } from '@/store';
import { useQueryLibrary } from '../library';
import History from '../history.vue';

enableAutoUnmount(afterEach);
afterEach(() => localStorage.clear());

function setup() {
  const pinia = createPinia();
  const user = useUserStore(pinia);
  user.account.user = 'alice';
  const sourceId = ref('dev');
  let library!: ReturnType<typeof useQueryLibrary>;
  const Harness = defineComponent({
    setup() {
      library = useQueryLibrary(sourceId, sourceId);
      return () => null;
    },
  });
  mount(App, {
    global: { plugins: [pinia, i18n] },
    slots: { default: () => h(Harness) },
  });
  return { user, sourceId, ...library };
}

const sql = 'SELECT id\nFROM orders';
const aliceKey = 'yearning:query-favorites:v1:alice';
describe('查询历史与收藏', () => {
  it('历史和编辑器共用收藏，按数据源和库去重，不改变原始语句', () => {
    const { history, favorites, sourceId, record, toggle, save, rename } =
      setup();
    record('shop', sql);
    const entry = history.value[0];
    expect(entry).toMatchObject({
      sourceId: 'dev',
      source: 'dev',
      schema: 'shop',
      sql,
    });
    toggle(entry, false);
    rename(entry, '  订单  ');
    save('shop', sql);
    save('archive', sql);
    sourceId.value = 'test';
    save('shop', sql);
    expect(favorites.value).toHaveLength(3);
    expect(favorites.value[2]).toMatchObject({ title: '订单', sql });
    toggle(entry, true);
    expect(favorites.value.map((item) => [item.sourceId, item.schema])).toEqual(
      [
        ['test', 'shop'],
        ['dev', 'archive'],
      ],
    );
    expect(history.value).toEqual([entry]);
    expect(JSON.parse(localStorage.getItem(aliceKey)!)).toEqual(
      favorites.value,
    );
  });
  it('切换账号隔离历史与收藏，不导入旧剪贴板或写入匿名收藏', () => {
    const clip = '[{"title":"legacy","desc":"select 2"}]';
    localStorage.setItem('clip', clip);
    const { user, history, favorites, save, record } = setup();
    expect(favorites.value).toEqual([]);
    save('shop', sql);
    record('shop', sql);
    user.account.user = '';
    save('shop', 'anonymous');
    expect(localStorage.getItem('yearning:query-favorites:v1:')).toBeNull();
    user.account.user = 'bob';
    expect(history.value).toEqual([]);
    expect(favorites.value).toEqual([]);
    save('other', 'SELECT 1');
    user.account.user = 'alice';
    expect(favorites.value.map((item) => item.sql)).toEqual([sql]);
    expect(localStorage.getItem('clip')).toBe(clip);
  });
  it('跨页同步，遇到损坏的存储不覆盖原内容', () => {
    const { favorites, save } = setup();
    save('shop', sql);
    localStorage.setItem(aliceKey, '[null]');
    window.dispatchEvent(new StorageEvent('storage', { key: aliceKey }));
    expect(favorites.value).toEqual([]);
    save('shop', 'SELECT 1');
    expect(localStorage.getItem(aliceKey)).toBe('[null]');
  });
  it('按来源、数据库和收藏名筛选，从历史插入完整语句', async () => {
    const entry = {
      sourceId: 'a',
      source: 'Dev',
      schema: 'shop',
      sql,
      createdAt: 1,
    };
    const wrapper = mount(History, {
      global: { plugins: [Antd, i18n] },
      props: {
        entries: [
          entry,
          { ...entry, sourceId: 'b', createdAt: 2 },
          { ...entry, schema: 'audit', createdAt: 3 },
          { ...entry, sql: 'SELECT 1', createdAt: 4 },
        ],
        favorites: [{ ...entry, title: 'Daily' }],
      },
    });
    const [source, schema] = wrapper.findAllComponents(Select);
    source.vm.$emit('update:value', 'a');
    await wrapper.vm.$nextTick();
    expect(wrapper.findAll('.history-entry')).toHaveLength(3);
    schema.vm.$emit('update:value', 'shop');
    await wrapper.vm.$nextTick();
    expect(wrapper.findAll('.history-entry')).toHaveLength(2);
    await wrapper.get('input.ant-input').setValue('daily');
    expect(wrapper.findAll('.history-entry')).toHaveLength(1);
    await wrapper.get('.actions .ant-btn-link').trigger('click');
    expect(wrapper.emitted('insert')).toEqual([[entry]]);
    await wrapper.get('.star').trigger('click');
    expect(wrapper.emitted('toggle')).toEqual([[entry, true]]);
  });
});
