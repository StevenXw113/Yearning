import { computed, shallowRef, watch, type Ref } from 'vue';
import { useEventListener } from '@vueuse/core';
import { useI18n } from 'vue-i18n';
import { App } from 'ant-design-vue';
import { useOrderStore, useUserStore } from '@/store';
import type { QueryEntry } from '@/store/module/order';

export function sameQuery(a: QueryEntry, b: QueryEntry) {
  return a.sourceId === b.sourceId && a.schema === b.schema && a.sql === b.sql;
}

function isEntry(item: QueryEntry) {
  return (
    item &&
    typeof item.sql === 'string' &&
    item.sql.trim() &&
    typeof item.sourceId === 'string' &&
    typeof item.source === 'string' &&
    typeof item.schema === 'string' &&
    typeof item.createdAt === 'number' &&
    Number.isFinite(new Date(item.createdAt).getTime()) &&
    (item.title === undefined || typeof item.title === 'string')
  );
}

export function useQueryLibrary(sourceId: Ref<string>, source: Ref<string>) {
  const { message } = App.useApp();
  const { t } = useI18n();
  const user = useUserStore();
  const orders = useOrderStore();
  const owner = computed(() => user.account?.user || '');
  const history = computed(() =>
    owner.value && orders.historyOwner === owner.value ? orders.history : [],
  );
  const favorites = shallowRef<QueryEntry[]>([]);
  const storageKey = computed(
    () => `yearning:query-favorites:v1:${owner.value}`,
  );

  function read(): QueryEntry[] {
    const items = JSON.parse(localStorage.getItem(storageKey.value) ?? '[]');
    if (!Array.isArray(items) || !items.every(isEntry))
      throw new Error('Invalid favorites');
    return items;
  }
  function reload() {
    favorites.value = [];
    if (!owner.value) return;
    try {
      favorites.value = read();
    } catch {
      message.error(t('query.favorites.readError'));
    }
  }
  watch(owner, reload, { immediate: true, flush: 'sync' });
  useEventListener(window, 'storage', (event) => {
    if (event.key === storageKey.value || event.key === null) reload();
  });

  function entry(schema: string, sql: string): QueryEntry {
    return {
      sql,
      sourceId: sourceId.value,
      source: source.value,
      schema,
      createdAt: Date.now(),
    };
  }
  const record = (schema: string, sql: string) =>
    orders.SET_QUERY_HISTORY(entry(schema, sql), owner.value);

  // 写入前重新读取，避免其他标签页新增的收藏被旧列表覆盖。旧 clip 没有账号，不导入。
  function update(
    item: QueryEntry,
    action: 'add' | 'remove' | 'rename',
    title?: string,
  ) {
    if (!owner.value || !item.sql.trim()) return;
    try {
      const items = read();
      const index = items.findIndex((saved) => sameQuery(item, saved));
      if (action === 'add') {
        if (index >= 0) {
          favorites.value = items;
          message.info({
            key: 'query-library',
            content: t('query.favorites.exists'),
          });
          return;
        }
        items.unshift({ ...item, createdAt: Date.now() });
      } else if (index < 0) {
        favorites.value = items;
        return;
      } else if (action === 'remove') items.splice(index, 1);
      else items[index].title = title?.trim();
      localStorage.setItem(storageKey.value, JSON.stringify(items));
      favorites.value = items;
      message.success({
        key: 'query-library',
        content: t(`query.favorites.${action}Done`),
      });
    } catch {
      message.error(t('query.favorites.writeError'));
    }
  }
  return {
    owner,
    history,
    favorites,
    record,
    save: (schema: string, sql: string) => update(entry(schema, sql), 'add'),
    toggle: (item: QueryEntry, saved: boolean) =>
      update(item, saved ? 'remove' : 'add'),
    rename: (item: QueryEntry, title: string) => update(item, 'rename', title),
  };
}
