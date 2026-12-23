<template>
  <a-space>
    <span>{{ $t('order.query.execute.time') }}:{{ executeTime }} ms</span>
  </a-space>
  <a-tabs v-model:activeKey="activeKey">
    <a-tab-pane
      v-for="(i, idx) in results"
      :key="idx"
      :tab="i.label || `${$t('common.result')} ${idx + 1}`"
    >
      <template v-if="isExport">
        <a-button
          size="small"
          type="primary"
          ghost
          @click="downloadXLS(i.data, i.field)"
          >{{ $t('common.export') }}
        </a-button>
        <br />
        <br />
      </template>
      <div>
        <a-table
          size="small"
          bordered
          :scroll="{ x: i.field.length * 200 + 100 }"
          table-layout="fixed"
          :columns="i.field"
          :data-source="i.data"
          :pagination="{
            showTotal: (total: number) => $t('common.count', { count: total }),
          }"
          @resize-column="handleResizeColumn"
        >
          <template #bodyCell="{ text }">
            <a-tooltip placement="topLeft">
              <template #title>
                <span>{{ text }}</span>
              </template>
              <div class="ellipsis" @click="copyText(text)">{{ text }}</div>
            </a-tooltip>
          </template>
        </a-table>
      </div>
    </a-tab-pane>
  </a-tabs>
</template>

<script lang="ts" setup>
  import type * as XLSXType from 'xlsx';
  import { computed, ref } from 'vue';
  import { useCommonStore } from '@/store';
  import { App } from 'ant-design-vue';
  const { message } = App.useApp();
  import { useI18n } from 'vue-i18n';
  import { encode, decode } from '@msgpack/msgpack';
  import { useClipboard } from '@vueuse/core';

  defineProps<{
    height: number;
    id: string;
  }>();

  const activeKey = ref(0);

  // 内网 HTTP 可能无法使用 Clipboard API，保留复制回退。
  const { copy } = useClipboard({ legacy: true });

  const commonStore = useCommonStore();

  const executeTime = ref(0);

  const { t } = useI18n();

  const isExport = ref(false);

  let results = ref<any[]>();

  const handleResizeColumn = (w: number, col: { width: number }) => {
    col.width = w;
  };

  const downloadXLS = async (data: any, title: any) => {
    const XLSX = await import('xlsx');
    const options = {
      '!cols': [
        { wpx: 100 },
        { wpx: 100 },
        { wpx: 100 },
        { wpx: 100 },
        { wpx: 100 },
      ],
    };

    const worksheet: XLSXType.WorkSheet = XLSX.utils.json_to_sheet(data, {
      header: title.map((item: any) => item.title),
    });
    worksheet['!cols'] = options['!cols'];
    const workbook: XLSXType.WorkBook = XLSX.utils.book_new();
    XLSX.utils.book_append_sheet(workbook, worksheet, 'Sheet1');
    XLSX.writeFile(workbook, 'Yearning_Table_Data.xlsx');
  };

  const sock = computed(() => commonStore.sock);

  // 额外结果集复用当前命令的元数据，无需重复请求。
  let pendingExtras: any[] = [];

  const runResults = (schema: string, sql: string, extras: any[] = []) => {
    commonStore.SET_SPINNING();
    pendingExtras = extras;
    const encoded: Uint8Array = encode({ type: 4, sql: sql, schema: schema });
    sock.value.send(encoded);
    const ws = sock.value.ws as any;
    if (ws.readyState === 1) {
      ws.onmessage = recv;
      return;
    }
    message.error(t('query.ws.error'));
    commonStore.SET_DISABLED_SPINNING();
  };

  const recv = async (e: any) => {
    const h = e.data as Blob;
    if (h === undefined) {
      return;
    }
    if (h.size > 0) {
      const resp = decode(await h.arrayBuffer()) as any;
      if (resp.heartbeat === 'pong') {
        return;
      }
      // 查询权限过期时留在当前页提示原因。
      if (resp.status) {
        message.error(t('query.expire'));
        results.value = [];
        pendingExtras = [];
        commonStore.SET_DISABLED_SPINNING();
        return;
      }
      if (resp.error !== '') {
        message.error(resp.error);
        results.value = [];
        pendingExtras = [];
      } else {
        const extra = pendingExtras;
        pendingExtras = [];
        isExport.value = resp.export;
        results.value = [...extra, ...(resp.results ?? [])];
        executeTime.value = resp.query_time;
        activeKey.value = 0;
        // 查询侧规则命中（如未锚定的 $regex）：只提示，结果照常展示
        resp.audit ? message.warning(resp.audit) : null;
      }
    }
    commonStore.SET_DISABLED_SPINNING();
  };

  const copyText = async (text: string) => {
    try {
      await copy(text);
      message.info(t('query.clip.is.paste'));
    } catch (e) {
      console.error(e);
    }
  };

  defineExpose({
    runResults,
  });
</script>

<style lang="less" scoped>
  .ellipsis {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: grab;
  }
</style>
