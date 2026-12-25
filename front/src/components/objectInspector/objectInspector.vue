<template>
  <section class="object-inspector">
    <div
      v-if="!collapsed"
      class="object-resizer"
      role="separator"
      tabindex="0"
      aria-orientation="horizontal"
      :aria-label="t('order.objects.resize')"
      :aria-valuemin="160"
      :aria-valuemax="800"
      :aria-valuenow="height"
      @pointerdown="startResize"
      @pointermove="resize"
      @pointerup="stopResize"
      @pointercancel="stopResize"
      @lostpointercapture="stopResize"
      @keydown="resizeKey"
      @dblclick="height = 280"
      ><span
    /></div>
    <div class="object-toolbar">
      <strong>{{ t('order.objects.title') }}</strong>
      <a-input-search
        v-if="engine?.resource === 'key'"
        v-model:value="keyInput"
        class="object-selector"
        :placeholder="t('order.objects.select.key')"
        :disabled="!database"
        @search="selectKey"
      />
      <a-select
        v-else
        v-model:value="selected"
        @select="collapsed = false"
        class="object-selector"
        show-search
        allow-clear
        :loading="loadingObjects"
        :disabled="!database || !engine"
        :placeholder="
          t(
            engine?.resource === 'collection'
              ? 'order.objects.select.collection'
              : 'order.objects.select.table',
          )
        "
        :options="objects.map((value) => ({ value, label: value }))"
      />
      <a-button
        type="text"
        size="small"
        :title="t('order.objects.refresh')"
        :aria-label="t('order.objects.refresh')"
        :disabled="!selected || collapsed"
        :loading="loading"
        @click="load(true)"
        ><ReloadOutlined
      /></a-button>
      <a-button
        type="text"
        size="small"
        :title="
          t(collapsed ? 'order.objects.expand' : 'order.objects.collapse')
        "
        :aria-label="
          t(collapsed ? 'order.objects.expand' : 'order.objects.collapse')
        "
        :aria-expanded="!collapsed"
        @click="collapsed = !collapsed"
      >
        <DownOutlined v-if="collapsed" /><UpOutlined v-else />
      </a-button>
    </div>
    <div
      v-if="!collapsed"
      class="object-body"
      :style="{ height: `${height}px` }"
    >
      <a-alert v-if="listError" type="error" :message="listError" show-icon>
        <template #action
          ><a-button size="small" @click="loadObjects">{{
            t('order.objects.retry')
          }}</a-button></template
        >
      </a-alert>
      <a-tabs v-if="tabs.length" v-model:active-key="activeTab" size="small">
        <a-tab-pane v-for="tab in tabs" :key="tab" :tab="tabTitle(tab)" />
      </a-tabs>
      <a-empty
        v-if="!selected"
        :description="t('order.objects.select.object')"
        :image="Empty.PRESENTED_IMAGE_SIMPLE"
      />
      <a-alert v-else-if="error" type="error" :message="error" show-icon>
        <template #action
          ><a-button size="small" @click="load(true)">{{
            t('order.objects.retry')
          }}</a-button></template
        >
      </a-alert>
      <a-spin v-else :spinning="loading">
        <div
          v-if="activeTab === 'preview' && !detail"
          class="object-preview-action"
        >
          <a-button :loading="loading" @click="load(true)">{{
            t('order.objects.preview.load')
          }}</a-button>
        </div>
        <template v-else-if="detail">
          <div v-if="detail.sampled" class="object-note">{{
            t('order.objects.sampled', { count: detail.sampled })
          }}</div>
          <pre v-if="detail.text" class="object-definition">{{
            detail.text
          }}</pre>
          <a-descriptions
            v-if="isOverview && detail.rows.length"
            bordered
            size="small"
            :column="{ xs: 1, md: 2 }"
          >
            <a-descriptions-item
              v-for="(value, key) in detail.rows[0]"
              :key="key"
              :label="columnTitle(String(key))"
            >
              <pre class="object-value">{{ display(value) }}</pre>
            </a-descriptions-item>
          </a-descriptions>
          <a-table
            v-else-if="detail.rows.length"
            size="small"
            :columns="columns"
            :data-source="detail.rows"
            :row-key="(_row: unknown, index?: number) => index ?? 0"
            :scroll="{ x: 'max-content' }"
            :pagination="{
              pageSize: 20,
              hideOnSinglePage: true,
              showSizeChanger: false,
            }"
          >
            <template #bodyCell="{ text }"
              ><span :title="display(text)">{{ display(text) }}</span></template
            >
          </a-table>
          <a-empty
            v-else-if="!detail.text"
            :image="Empty.PRESENTED_IMAGE_SIMPLE"
          />
          <div v-if="detail.more" class="object-note">
            <a-button
              v-if="detail.cursor"
              size="small"
              @click="load(true, detail.cursor)"
              >{{ t('order.objects.next') }}</a-button
            >
            <span v-else>{{ t('order.objects.limited') }}</span>
          </div>
        </template>
      </a-spin>
    </div>
  </section>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, ref, watch } from 'vue';
  import { Empty } from 'ant-design-vue';
  import {
    DownOutlined,
    UpOutlined,
    ReloadOutlined,
  } from '@ant-design/icons-vue';
  import { useI18n } from 'vue-i18n';
  import type { EngineDescriptor } from '@/apis/engines';
  import { inspectObject, type ObjectDetail } from '@/apis/objects';
  import { queryTableList } from '@/apis/source';

  const props = defineProps<{
    startCollapsed?: boolean;
    sourceId: string;
    database: string;
    engine?: EngineDescriptor;
  }>();
  const selected = defineModel<string>({ default: '' });
  const { t, te } = useI18n();
  const tabs = computed(() => props.engine?.object_tabs || []);
  const activeTab = ref('');
  const objects = ref<string[]>([]);
  const keyInput = ref('');
  const loadingObjects = ref(false);
  const listError = ref('');
  const loading = ref(false);
  const error = ref('');
  const detail = ref<ObjectDetail>();
  const collapsed = ref(!!props.startCollapsed);
  const height = ref(280);
  const cache = new Map<string, ObjectDetail>();
  let controller: AbortController | undefined;
  let listVersion = 0;
  let listController: AbortController | undefined;
  const identity = computed(() =>
    JSON.stringify([
      props.sourceId,
      props.database,
      selected.value,
      activeTab.value,
    ]),
  );
  const isOverview = computed(() =>
    ['overview', 'key', 'options'].includes(activeTab.value),
  );
  const tabTitle = (tab: string) => {
    const key =
      tab === 'fields' && props.engine?.resource === 'collection'
        ? 'sampled'
        : tab === 'definition' &&
            ['mysql', 'doris'].includes(props.engine?.kind || '')
          ? 'create'
          : tab === 'definition' && props.engine?.kind === 'postgres'
            ? 'catalog'
            : tab;
    return t(`order.objects.tab.${key}`);
  };
  const normalizeColumn = (key: string) =>
    key.replace(/([a-z])([A-Z])/g, '$1_$2').toLowerCase();
  const columnTitle = (key: string) => {
    const normalized = normalizeColumn(key);
    const path = `order.objects.column.${normalized}`;
    return te(path) ? t(path) : key;
  };
  const display = (value: unknown): string =>
    value == null
      ? '—'
      : typeof value === 'object'
        ? JSON.stringify(value, null, 2)
        : String(value);
  const columnOrder: Record<string, string[]> = {
    fields: [
      'field',
      'type',
      'null',
      'key',
      'default',
      'extra',
      'comment',
      'collation',
      'privileges',
    ],
    indexes: [
      'index_name',
      'column_name',
      'seq',
      'non_unique',
      'index_type',
      'table',
    ],
    constraints: [
      'name',
      'type',
      'column_name',
      'definition',
      'expression',
      'referenced_schema',
      'referenced_table',
      'referenced_column',
      'on_update',
      'on_delete',
    ],
    partitions: [
      'partition_name',
      'partition_id',
      'state',
      'partition_key',
      'range',
      'distribution_key',
      'buckets',
      'replication_num',
      'data_size',
    ],
    properties: ['property', 'value'],
  };
  const columns = computed(() => {
    const order = columnOrder[activeTab.value] || [];
    const rank = (key: string) => {
      const index = order.indexOf(normalizeColumn(key));
      return index < 0 ? order.length : index;
    };
    return [...new Set((detail.value?.rows || []).flatMap(Object.keys))]
      .sort((a, b) => rank(a) - rank(b))
      .map((key) => ({
        title: columnTitle(key),
        dataIndex: key,
        width: key === 'comment' || key === 'definition' ? 320 : 160,
        ellipsis: true,
      }));
  });
  const errorText = (e: unknown) => {
    const err = e as {
      response?: { data?: { text?: string } };
      message?: string;
    };
    return err.response?.data?.text || t('order.objects.failed');
  };

  async function loadObjects() {
    listController?.abort();
    const request = new AbortController();
    listController = request;
    const version = ++listVersion;
    listError.value = '';
    objects.value = [];
    loadingObjects.value = false;
    if (
      !props.sourceId ||
      !props.database ||
      !props.engine ||
      props.engine.resource === 'key'
    )
      return;
    loadingObjects.value = true;
    try {
      const { data } = await queryTableList(
        props.sourceId,
        props.database,
        true,
        request.signal,
      );
      if (version !== listVersion) return;
      if (data.code !== 1200) {
        listError.value = data.text;
        return;
      }
      objects.value = data.payload || [];
    } catch (e) {
      if (version === listVersion) listError.value = errorText(e);
    } finally {
      if (version === listVersion) loadingObjects.value = false;
    }
  }

  async function load(refresh = false, cursor = '') {
    controller?.abort();
    loading.value = false;
    error.value = '';
    detail.value = undefined;
    if (
      collapsed.value ||
      !selected.value ||
      !props.sourceId ||
      !props.database ||
      !activeTab.value
    )
      return;
    if (activeTab.value === 'preview' && !refresh) return;
    const key = identity.value;
    if (refresh) cache.delete(key);
    if (!refresh && cache.has(key)) {
      detail.value = cache.get(key);
      return;
    }
    const request = new AbortController();
    controller = request;
    loading.value = true;
    try {
      const { data } = await inspectObject(
        {
          source_id: props.sourceId,
          data_base: props.database,
          object: selected.value,
          tab: activeTab.value,
          cursor,
        },
        request.signal,
      );
      if (request.signal.aborted || key !== identity.value) return;
      if (data.code !== 1200) {
        error.value = data.text;
        return;
      }
      detail.value = data.payload;
      if (activeTab.value !== 'preview') {
        if (cache.size >= 16) cache.delete(cache.keys().next().value!);
        cache.set(key, data.payload);
      }
    } catch (e) {
      if (!request.signal.aborted && key === identity.value)
        error.value = errorText(e);
    } finally {
      if (controller === request) loading.value = false;
    }
  }

  function selectKey() {
    selected.value = keyInput.value;
    if (collapsed.value) collapsed.value = false;
  }
  watch(
    [() => props.sourceId, () => props.database, () => props.engine?.kind],
    () => {
      controller?.abort();
      selected.value = '';
      keyInput.value = '';
      detail.value = undefined;
      error.value = '';
      cache.clear();
      activeTab.value = tabs.value[0] || '';
      loadObjects();
    },
    { immediate: true },
  );
  watch(listError, (error) => {
    if (error && props.startCollapsed) collapsed.value = false;
  });
  watch([identity, collapsed], () => {
    load();
  });
  onBeforeUnmount(() => {
    controller?.abort();
    listController?.abort();
    listVersion++;
  });

  let drag: { id: number; y: number; height: number } | undefined;
  const setHeight = (value: number) => {
    height.value = Math.min(800, Math.max(160, value));
  };
  function startResize(event: PointerEvent) {
    if (event.button !== 0) return;
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
    drag = { id: event.pointerId, y: event.clientY, height: height.value };
    event.preventDefault();
  }
  function resize(event: PointerEvent) {
    if (drag?.id === event.pointerId)
      setHeight(drag.height + event.clientY - drag.y);
  }
  function stopResize() {
    drag = undefined;
  }
  function resizeKey(event: KeyboardEvent) {
    if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return;
    event.preventDefault();
    setHeight(
      event.key === 'Home'
        ? 160
        : event.key === 'End'
          ? 800
          : height.value + (event.key === 'ArrowUp' ? -20 : 20),
    );
  }
</script>

<style scoped>
  .object-inspector {
    min-width: 0;
    margin-top: 12px;
    border-top: 1px solid var(--ui-border);
  }
  .object-toolbar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    padding: 8px 0;
  }
  .object-toolbar strong {
    font-size: 13px;
    margin-right: auto;
  }
  .object-selector {
    width: 240px;
    max-width: 100%;
  }
  .object-body {
    overflow: auto;
    min-height: 160px;
  }
  .object-body :deep(.ant-tabs-nav) {
    margin-bottom: 12px;
  }
  .object-definition,
  .object-value {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-family: var(--ui-font-mono, monospace);
    font-size: 12px;
    margin: 0;
  }
  .object-definition {
    padding: 12px;
    background: var(--ui-surface-muted, var(--ui-surface));
    user-select: text;
  }
  .object-value {
    max-height: 180px;
    overflow: auto;
  }
  .object-note {
    color: var(--ui-text-muted);
    font-size: 12px;
    padding: 6px 0;
  }
  .object-preview-action {
    display: flex;
    justify-content: center;
    padding: 32px;
  }
  .object-resizer {
    display: flex;
    justify-content: center;
    align-items: center;
    height: 10px;
    cursor: ns-resize;
    touch-action: none;
  }
  .object-resizer span {
    width: 36px;
    height: 3px;
    border-radius: 3px;
    background: var(--ui-border);
  }
  .object-resizer:focus-visible {
    outline: 2px solid var(--ui-primary, #1677ff);
  }
  @media (max-width: 600px) {
    .object-selector {
      width: 100%;
      order: 4;
    }
  }
</style>
