<template>
  <div v-if="state !== 'idle'" class="results" :class="{ manual: !preview }">
    <template v-if="preview">
      <div class="object-title">
        <KeyOutlined v-if="preview.redis" /><TableOutlined v-else />
        <span class="schema" :title="preview.schema">{{ preview.schema }}</span
        ><span>/</span>
        <strong>{{ preview.title }}</strong>
        <a-button
          type="text"
          size="small"
          :title="t('query.key.copy')"
          :aria-label="t('query.key.copy')"
          @click="copyText(preview.title)"
        >
          <template #icon><CopyOutlined /></template>
        </a-button>
      </div>
      <dl
        v-if="metadata.length"
        class="metadata"
        :aria-label="t('query.key.meta')"
      >
        <div v-for="row in metadata" :key="row.field">
          <dt>{{ t(`query.key.${row.field}`) }}</dt
          ><dd>{{ row.value }}</dd>
        </div>
        <a-button
          v-if="isExport"
          type="text"
          size="small"
          :title="t('query.key.export')"
          :aria-label="t('query.key.export')"
          @click="
            downloadXLS(metadata, [{ title: 'field' }, { title: 'value' }])
          "
          ><template #icon><DownloadOutlined /></template
        ></a-button>
      </dl>
      <div class="statement">
        <code>{{ preview.sql }}</code>
        <a-button
          type="text"
          size="small"
          :aria-label="t('query.command.copy')"
          :title="t('query.command.copy')"
          @click="copyText(preview.sql)"
          ><template #icon><CopyOutlined /></template
        ></a-button>
      </div>
    </template>
    <a-alert v-if="state === 'error'" show-icon type="error" :message="error" />
    <a-skeleton
      v-else-if="state === 'loading'"
      active
      :title="false"
      :paragraph="{ rows: 3 }"
    />
    <template v-else>
      <a-alert
        v-if="hasMore || (current?.truncated ?? truncated)"
        type="warning"
        show-icon
        :message="t('query.truncated')"
      />
      <a-tabs
        v-if="results.length > 1"
        v-model:activeKey="activeKey"
        size="small"
      >
        <a-tab-pane
          v-for="(_, idx) in results"
          :key="idx"
          :tab="`${t('common.result')} ${idx + 1}`"
        />
      </a-tabs>
      <div class="result-tools">
        <strong v-if="results.length <= 1">{{
          t(preview?.redis ? 'query.key.value' : 'common.result')
        }}</strong>
        <span role="status">{{
          t('common.count', { count: current?.data?.length ?? 0 })
        }}</span>
        <span class="duration" :title="t('order.query.execute.time')"
          ><ClockCircleOutlined />{{ executeTime }} ms</span
        >
        <a-button
          v-if="isExport && current?.data?.length"
          size="small"
          @click="downloadXLS(current.data, current.field)"
          ><template #icon><DownloadOutlined /></template
          >{{ t('common.export') }}</a-button
        >
      </div>
      <a-table
        v-if="current?.field?.length"
        :key="activeKey"
        size="small"
        bordered
        :scroll="{ x: current.field.length * 160, y: height }"
        table-layout="fixed"
        :columns="current.field"
        :data-source="current.data || []"
        :row-key="rowKey"
        :pagination="{ hideOnSinglePage: true, showSizeChanger: true }"
        @resize-column="handleResizeColumn"
      >
        <template #bodyCell="{ text }">
          <button
            type="button"
            class="cell"
            :class="{ wrap: preview?.redis }"
            :title="`${t('common.copy')}: ${format(text)}`"
            @click="copyText(format(text))"
            >{{ format(text) }}</button
          >
        </template>
      </a-table>
      <a-empty v-else :description="t('query.result.empty')" />
    </template>
  </div>
</template>

<script lang="ts" setup>
  import type * as XLSXType from 'xlsx';
  import { computed, ref, shallowRef } from 'vue';
  import {
    ClockCircleOutlined,
    CopyOutlined,
    DownloadOutlined,
    KeyOutlined,
    TableOutlined,
  } from '@ant-design/icons-vue';
  import { useCommonStore } from '@/store';
  import { App } from 'ant-design-vue';
  import { useI18n } from 'vue-i18n';
  import { encode, decode } from '@msgpack/msgpack';
  import { useClipboard } from '@vueuse/core';
  import type { Preview } from './preview';
  const emit = defineEmits<{ sent: [schema: string, sql: string] }>();
  defineProps<{ height: number; id: string }>();
  const { message } = App.useApp();
  const { t } = useI18n();
  const { copy } = useClipboard({ legacy: true });
  const commonStore = useCommonStore();
  const activeKey = ref(0);
  const executeTime = ref(0);
  const isExport = ref(false);
  const state = ref<'idle' | 'loading' | 'success' | 'error'>('idle');
  const error = ref('');
  const truncated = ref(false);
  const hasMore = ref(false);
  const preview = shallowRef<Preview>();
  const results = ref<any[]>([]);
  const current = computed(() => results.value[activeKey.value]);
  const metadata = computed(() => {
    const d = preview.value?.redis;
    if (!d) return [];
    const rows = [{ field: 'type', value: d.type }];
    if (typeof d.ttl === 'number')
      rows.push({
        field: 'ttl',
        value:
          d.ttl === -1
            ? t('query.key.forever')
            : d.ttl === -2
              ? t('query.key.missing')
              : `${d.ttl} s`,
      });
    if (typeof d.size === 'number')
      rows.push({ field: 'size', value: `${d.size} B` });
    if (d.encoding) rows.push({ field: 'encoding', value: d.encoding });
    return rows;
  });
  const format = (text: unknown) =>
    text == null
      ? 'NULL'
      : typeof text === 'object'
        ? JSON.stringify(text)
        : String(text);
  // 结果行不一定有主键，界面使用的行号不应混入导出数据。
  const keys = new WeakMap<object, number>();
  let nextKey = 0;
  const rowKey = (row: object) => {
    if (!keys.has(row)) keys.set(row, ++nextKey);
    return keys.get(row)!;
  };
  const handleResizeColumn = (w: number, col: { width: number }) => {
    col.width = w;
  };
  const downloadXLS = async (data: any[], title: { title: string }[]) => {
    const XLSX = await import('xlsx');
    const worksheet: XLSXType.WorkSheet = XLSX.utils.json_to_sheet(data, {
      header: title.map((item) => item.title),
    });
    worksheet['!cols'] = title.map(() => ({ wpx: 100 }));
    const workbook = XLSX.utils.book_new();
    XLSX.utils.book_append_sheet(workbook, worksheet, 'Sheet1');
    XLSX.writeFile(workbook, 'Yearning_Table_Data.xlsx');
  };
  const fail = (reason: string) => {
    state.value = 'error';
    error.value = reason;
  };
  const runResults = (schema: string, sql: string, object?: Preview) => {
    if (commonStore.spinning) return;
    results.value = [];
    isExport.value = false;
    preview.value = object;
    const sock = commonStore.sock;
    const ws: WebSocket = sock.ws;
    if (ws?.readyState !== WebSocket.OPEN) return fail(t('query.ws.notReady'));
    state.value = 'loading';
    commonStore.SET_SPINNING();

    let settled = false;
    const finish = (reason?: string) => {
      if (settled) return;
      settled = true;
      clearTimeout(timeout);
      ws.removeEventListener('message', receive);
      ws.removeEventListener('close', disconnected);
      // VueUse 在心跳超时关闭时会先清空 sock.ws，按连接实例区分新旧数据源。
      if (sock !== commonStore.sock) return;
      if (reason) fail(reason);
      commonStore.SET_DISABLED_SPINNING();
    };
    const disconnected = () => finish(t('query.ws.interrupted'));
    const receive = async ({ data }: MessageEvent<Blob>) => {
      try {
        const resp = decode(await data.arrayBuffer()) as any;
        if (settled || resp.heartbeat === 'pong' || ws !== commonStore.sock.ws)
          return;
        if (resp.status || resp.error)
          return finish(resp.status ? t('query.expire') : resp.error);
        results.value = resp.results ?? [];
        isExport.value = resp.export;
        truncated.value = resp.truncated;
        hasMore.value = resp.has_more;
        executeTime.value = resp.query_time ?? 0;
        activeKey.value = 0;
        state.value = 'success';
        finish();
        if (resp.audit) message.warning(resp.audit);
      } catch {
        finish(t('query.ws.invalid'));
      }
    };
    // 引擎读取上限 65 秒。连接长时间无响应时换连接，防止迟到的结果被下一次查询接收。
    const timeout = setTimeout(() => {
      finish(t('query.ws.timeout'));
      ws.close();
    }, 90_000);
    // 保留 VueUse 的 onmessage，以便它在收到 pong 时清除心跳超时计时器。
    ws.addEventListener('message', receive);
    ws.addEventListener('close', disconnected);
    try {
      if (sock.send(encode({ type: 4, sql, schema }), false) === false)
        return disconnected();
    } catch {
      return disconnected();
    }
    emit('sent', schema, sql);
  };
  const copyText = async (text: string) => {
    try {
      await copy(text);
      message.success(t('query.copied'));
    } catch {
      message.error(t('query.copy.failed'));
    }
  };
  defineExpose({ runResults });
</script>

<style scoped>
  .manual {
    margin-top: 16px;
  }
  .object-title,
  .metadata,
  .metadata div,
  .statement,
  .result-tools,
  .duration {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .object-title {
    margin: 6px 0 12px;
    font-size: 16px;
    color: var(--ui-text-muted);
    overflow-wrap: anywhere;
  }
  .schema {
    flex: none;
    max-width: 30%;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .object-title strong {
    color: var(--ui-text);
    font-family: Consolas, monospace;
    white-space: pre-wrap;
    min-width: 0;
  }
  .object-title > .anticon {
    color: var(--ui-focus);
  }
  .metadata {
    flex-wrap: wrap;
    gap: 8px 28px;
    margin: 0 0 16px;
  }
  .metadata dt,
  .result-tools,
  .statement .ant-btn,
  .object-title .ant-btn {
    color: var(--ui-text-muted);
  }
  .metadata dd {
    margin: 0;
    overflow-wrap: anywhere;
    font-weight: 500;
  }
  .metadata .ant-btn {
    margin-left: auto;
  }
  .statement {
    background: var(--ui-surface-2);
    border-radius: var(--ui-radius);
    padding: 10px 12px;
    margin-bottom: 14px;
    justify-content: space-between;
  }
  .statement code {
    font:
      14px/1.65 Consolas,
      monospace;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .result-tools {
    flex-wrap: wrap;
    gap: 8px 16px;
    min-height: 36px;
    margin: 0 0 8px;
    font-variant-numeric: tabular-nums;
  }
  .result-tools strong {
    font-size: 15px;
    color: var(--ui-text);
  }
  .result-tools .ant-btn {
    margin-left: auto;
  }
  .duration {
    gap: 6px;
  }
  .cell {
    display: block;
    border: 0;
    background: none;
    white-space: pre;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: copy;
    text-align: left;
    color: inherit;
    font: inherit;
    padding: 0;
    width: 100%;
    min-height: 22px;
  }
  .cell:hover {
    color: var(--ui-focus);
  }
  .cell.wrap {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-family: Consolas, monospace;
  }
  .cell:focus-visible {
    outline-offset: 1px;
  }
  .results :deep(.ant-table-pagination) {
    margin: 12px 0 0;
    justify-content: flex-start;
  }
  @media (max-width: 767px) {
    .metadata {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 6px 16px;
    }
    .metadata .ant-btn {
      justify-self: start;
      margin-left: 0;
    }
    .object-title {
      font-size: 14px;
      align-items: flex-start;
    }

    .result-tools {
      gap: 8px;
    }
  }
</style>
