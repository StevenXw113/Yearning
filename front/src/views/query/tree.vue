<template>
  <div class="browser">
    <a-input
      v-model:value="search"
      :placeholder="searchLabel"
      :aria-label="searchLabel"
      allow-clear
      @keydown.esc="search = ''"
    >
      <template #prefix><SearchOutlined /></template>
    </a-input>
    <a-tooltip
      v-if="redis"
      :title="t('query.sample.details')"
      :trigger="['hover', 'focus', 'click']"
    >
      <button class="sample" type="button"
        ><InfoCircleOutlined />{{ t('query.sample') }}</button
      >
    </a-tooltip>
    <div ref="viewport" class="viewport">
      <a-skeleton
        v-if="loading"
        active
        :title="false"
        :paragraph="{ rows: 4 }"
      />
      <div v-else-if="!visible.length" class="empty" role="status">
        <p>{{
          failure || t(term ? 'query.search.none' : 'query.tree.empty')
        }}</p>
        <a-button v-if="!term || failure" size="small" @click="initial">{{
          t('common.refresh')
        }}</a-button>
        <a-button v-else size="small" type="link" @click="search = ''">{{
          t('query.search.clear')
        }}</a-button>
      </div>
      <a-tree
        v-else
        block-node
        :motion="null"
        :tree-data="visible"
        :height="height || 320"
        :expanded-keys="expandedKeys"
        :selected-keys="selected ? [selected] : []"
        @expand="onExpand"
        @select="onSelect"
      >
        <template #title="{ dataRef: item }">
          <button
            v-if="!item.isLeaf"
            type="button"
            class="node database"
            :aria-expanded="expandedKeys.includes(item.key)"
            @click.stop="toggle(item)"
            @keydown.stop
          >
            <DatabaseOutlined /><span class="label" :title="item.title">{{
              item.title
            }}</span>
            <LoadingOutlined v-if="pending.has(item.key)" />
            <span v-else-if="item.children" class="count">{{
              item.children.length
            }}</span>
          </button>
          <a-dropdown
            v-else
            :trigger="
              redis || hbase ? ['contextmenu'] : ['click', 'contextmenu']
            "
          >
            <button
              type="button"
              class="node object"
              :title="item.title"
              :aria-label="item.title"
              @click.stop="activate(item)"
              @keydown.stop
            >
              <LoadingOutlined v-if="inspecting === item.key" /><KeyOutlined
                v-else-if="redis"
              /><TableOutlined v-else />
              <span class="label">{{
                item.title.slice(
                  0,
                  item.title.length - suffixLength(item.title),
                )
              }}</span>
              <span v-if="suffixLength(item.title)" class="suffix">{{
                item.title.slice(-suffixLength(item.title))
              }}</span>
              <MoreOutlined v-if="!redis && !hbase" />
            </button>
            <template #overlay>
              <a-menu>
                <a-menu-item v-if="!hbase" key="data" @click="showData(item)">{{
                  t(redis ? 'query.show.key' : 'query.show.table')
                }}</a-menu-item>
                <a-menu-item
                  v-if="!redis"
                  key="structure"
                  @click="showStructure(item)"
                  >{{ t('query.show.arch') }}</a-menu-item
                >
              </a-menu>
            </template>
          </a-dropdown>
        </template>
      </a-tree>
    </div>
  </div>
  <a-modal
    v-model:open="fieldsOpen"
    :title="fieldsTitle"
    :footer="null"
    width="740px"
  >
    <a-table
      :data-source="fields"
      :columns="fieldColumns"
      :pagination="false"
      size="small"
      :scroll="{ x: 540 }"
    />
  </a-modal>
</template>

<script lang="ts" setup>
  import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue';
  import { useElementSize } from '@vueuse/core';
  import { useRoute } from 'vue-router';
  import { useI18n } from 'vue-i18n';
  import {
    DatabaseOutlined,
    InfoCircleOutlined,
    KeyOutlined,
    LoadingOutlined,
    MoreOutlined,
    SearchOutlined,
    TableOutlined,
  } from '@ant-design/icons-vue';
  import { App } from 'ant-design-vue';
  import { inspectObject } from '@/apis/objects';
  import { queryRedisKey, querySchemaList, queryTable } from '@/apis/query';
  import { useCommonStore } from '@/store';
  import type { Preview } from './preview';

  interface TreeItem {
    key: string;
    title: string;
    db_type?: number;
  }
  interface Leaf extends TreeItem {
    schema: string;
    object: string;
    isLeaf: true;
  }
  interface Database extends TreeItem {
    isLeaf: false;
    children?: Leaf[];
  }
  const emit = defineEmits<{ showTableRef: [preview: Preview] }>();
  const { message } = App.useApp();
  const { t } = useI18n();
  const commonStore = useCommonStore();
  const route = useRoute();
  // 父组件按数据源切换整棵树，忽略卸载后到达的旧请求。
  const sourceId = route.query.source_id as string;
  let disposed = false;
  onBeforeUnmount(() => {
    disposed = true;
  });
  const databases = ref<Database[]>([]);
  const dbType = computed(
    () => databases.value[0]?.db_type ?? Number(route.query.db_type),
  );
  const redis = computed(() => dbType.value === 3);
  const hbase = computed(() => dbType.value === 5);
  const loading = ref(false);
  const pending = ref(new Set<string>());
  const failure = ref('');
  const inspecting = ref('');
  let detailRequest = 0;
  const selected = ref('');
  const viewport = ref<HTMLElement>();
  const { height } = useElementSize(viewport);
  const search = ref('');
  const searchLabel = computed(() =>
    t(redis.value ? 'query.search.key' : 'query.search.table'),
  );
  const term = computed(() => search.value.trim().toLowerCase());
  const suffixLength = (title: string) => (title.length > 24 ? 8 : 0);
  const expanded = ref<string[]>([]);
  const filteredExpanded = ref<string[]>([]);
  const expandedKeys = computed(() =>
    term.value ? filteredExpanded.value : expanded.value,
  );
  const matches = (item: TreeItem) =>
    item.title.toLowerCase().includes(term.value);
  const visible = computed(() => {
    if (!term.value) return databases.value;
    return databases.value.flatMap((db) => {
      if (matches(db)) return [db];
      const children = db.children?.filter(matches);
      return children?.length ? [{ ...db, children }] : [];
    });
  });
  watch(term, () => {
    filteredExpanded.value = visible.value
      .filter(
        (db) => db.children?.some(matches) || expanded.value.includes(db.key),
      )
      .map((db) => db.key);
  });

  const initial = async () => {
    loading.value = true;
    failure.value = '';
    commonStore.SET_SCHEMA('');
    commonStore.SET_SCHEMA_List({
      schema: [],
      source: route.query.source as string,
      source_id: sourceId,
    });
    try {
      const { data } = await querySchemaList(sourceId);
      if (disposed) return;
      if (data.code !== 1200) {
        failure.value = data.text || t('query.tree.error');
        return;
      }
      databases.value = (data.payload || []).map((item: TreeItem) => ({
        ...item,
        isLeaf: false,
      }));
      commonStore.SET_SCHEMA_List({
        schema: databases.value.map((item) => item.key),
        source: route.query.source as string,
        source_id: sourceId,
      });
      if (hbase.value && databases.value.length)
        commonStore.SET_SCHEMA(databases.value[0].key);
    } catch {
      failure.value = t('query.tree.error');
    } finally {
      loading.value = false;
    }
  };
  onMounted(initial);

  const toggle = async (item: Database) => {
    const db = databases.value.find((d) => d.key === item.key);
    if (!db) return;
    const keys = term.value ? filteredExpanded : expanded;
    if (keys.value.includes(db.key)) {
      keys.value = keys.value.filter((key) => key !== db.key);
      return;
    }
    keys.value.push(db.key);
    if (pending.value.has(db.key) || (term.value && db.children)) return;
    pending.value.add(db.key);
    try {
      const { data } = await queryTable(sourceId, db.title);
      if (disposed) return;
      if (data.code !== 1200) {
        keys.value = keys.value.filter((key) => key !== db.key);
        return;
      }
      // 同名对象按库区分，SQL 仍用引擎返回的限定名。
      db.children = (data.payload?.table || []).map((child: TreeItem) => ({
        key: JSON.stringify([db.key, child.key]),
        title: child.title,
        object: child.key,
        schema: db.title,
        isLeaf: true,
      }));
    } catch {
      keys.value = keys.value.filter((key) => key !== db.key);
      if (!disposed) message.error(t('query.tree.error'));
    } finally {
      pending.value.delete(db.key);
    }
  };
  const onExpand = (_: unknown, { node }: any) => toggle(node.dataRef);
  const onSelect = (_: unknown, { node }: any) => {
    if (node.dataRef.isLeaf) activate(node.dataRef);
    else toggle(node.dataRef);
  };
  const activate = (item: Leaf) => {
    if (redis.value) showData(item);
    else if (hbase.value) showStructure(item);
  };
  const open = (item: Leaf, preview: Preview) => {
    if (commonStore.spinning || disposed) return;
    selected.value = item.key;
    emit('showTableRef', preview);
  };
  const showData = async (item: Leaf) => {
    const { object: key, schema, title } = item;
    if (redis.value) {
      if (inspecting.value === item.key || commonStore.spinning) return;
      const request = ++detailRequest;
      inspecting.value = item.key;
      try {
        const { data } = await queryRedisKey(sourceId, schema, key);
        if (disposed || request !== detailRequest || data.code !== 1200) return;
        if (!data.payload?.sql) {
          message.warning(t('query.key.expired', { key }));
          return;
        }
        open(item, {
          schema,
          title,
          sql: data.payload.sql,
          redis: data.payload,
        });
      } catch {
        if (!disposed && request === detailRequest)
          message.error(t('query.tree.error'));
      } finally {
        if (request === detailRequest) inspecting.value = '';
      }
      return;
    }
    open(item, {
      schema,
      title,
      sql:
        dbType.value === 2
          ? JSON.stringify({ find: key, limit: 20 })
          : dbType.value === 1
            ? `SELECT * FROM "${key}"`
            : `select * from ${key}`,
    });
  };

  const fieldsOpen = ref(false);
  const fieldsTitle = ref('');
  const fields = ref<Record<string, unknown>[]>([]);
  const fieldColumns = ['field', 'type', 'comment', 'extra'].map(
    (dataIndex) => ({ dataIndex, title: dataIndex }),
  );
  const showStructure = async (item: Leaf) => {
    const { object: key, schema, title } = item;
    if (hbase.value) {
      if (inspecting.value === item.key) return;
      const request = ++detailRequest;
      inspecting.value = item.key;
      try {
        const { data } = await inspectObject({
          source_id: sourceId,
          data_base: schema,
          object: key,
          tab: 'fields',
        });
        if (
          disposed ||
          request !== detailRequest ||
          data.code !== 1200 ||
          !data.payload
        )
          return;
        fields.value = data.payload.rows.map((field, i) => ({
          ...field,
          key: i,
        }));
        fieldsTitle.value = `${schema}:${key}`;
        fieldsOpen.value = true;
      } catch {
        if (!disposed && request === detailRequest)
          message.error(t('query.show.arch') + ' · HBase Thrift2');
      } finally {
        if (request === detailRequest) inspecting.value = '';
      }
      return;
    }
    open(item, {
      schema,
      title,
      sql:
        dbType.value === 2
          ? JSON.stringify({ listIndexes: key })
          : dbType.value === 1
            ? `SELECT column_name, data_type, is_nullable, column_default FROM information_schema.columns WHERE table_schema = '${schema}' AND table_name = '${key}' ORDER BY ordinal_position`
            : `SHOW COLUMNS FROM ${key}`,
    });
  };
</script>

<style scoped>
  .browser {
    display: flex;
    flex-direction: column;
    height: 100%;
    gap: 10px;
    padding-bottom: 12px;
  }
  .viewport {
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }
  .browser :deep(.ant-input-prefix),
  .sample,
  .count,
  .node .anticon {
    color: var(--ui-text-muted);
  }
  .browser :deep(input::placeholder) {
    color: var(--ui-text-muted);
  }
  .node,
  .sample {
    display: flex;
    align-items: center;
    gap: 8px;
    background: none;
    border: 0;
    color: inherit;
    text-align: left;
    font: inherit;
    padding: 0;
  }
  .sample {
    color: var(--ui-text-muted);
    font-size: 13px;
    align-self: flex-start;
    min-height: 24px;
  }
  .sample:hover {
    color: var(--ui-focus);
  }
  .browser :deep(.ant-tree-treenode) {
    width: 100%;
    max-width: 100%;
    align-items: center;
    padding-bottom: 2px;
  }
  .browser :deep(.ant-tree-node-content-wrapper) {
    min-width: 0;
    padding: 0 6px;
  }
  .browser :deep(.ant-tree-switcher-noop) {
    display: none;
  }
  .browser :deep(.ant-tree-node-selected) {
    background: var(--ui-accent-soft);
    color: var(--ui-focus);
  }
  .node {
    width: 100%;
    min-height: 34px;
  }
  .node:focus-visible,
  .sample:focus-visible {
    outline-offset: -2px;
  }
  .database {
    font-weight: 600;
  }
  .count {
    margin-left: auto;
    font-weight: 400;
    font-size: 13px;
    font-variant-numeric: tabular-nums;
  }
  .object {
    font:
      13px/1.5 Consolas,
      monospace;
  }
  .label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .suffix {
    margin-left: -8px;
    flex: none;
    white-space: pre;
  }
  .object :deep(.anticon-more) {
    margin-left: auto;
  }
  .empty {
    text-align: center;
    color: var(--ui-text-muted);
    margin-top: 24px;
  }
  @media (pointer: coarse) {
    .node {
      min-height: 44px;
    }
  }
</style>
