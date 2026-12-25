<template>
  <a-alert
    v-if="loadFailed"
    type="error"
    role="alert"
    show-icon
    :message="translate('common.loadFailed')"
    ><template #action
      ><a-button size="small" @click="manual()">{{
        translate('common.retryLoad')
      }}</a-button></template
    ></a-alert
  >
  <a-table
    v-bind="restAttrs"
    ref="tableEl"
    :class="{ 'tbl-fixed': isResizable }"
    :columns="renderCols"
    :size="props.size"
    :data-source="props.tblRef.data"
    :loading="loading"
    :aria-busy="loading"
    :pagination="pagination"
    :bordered="props.bordered"
    :table-layout="isResizable ? 'fixed' : 'auto'"
    :scroll="tableScroll"
    expand-row-by-click
    @change="currentPage"
    @expand="fillCellTitles"
    @resize-column="handleResizeColumn"
  >
    <template v-for="(_, name) in $slots" #[name]="slotData">
      <slot :name="name" v-bind="slotData"></slot>
    </template>
  </a-table>
</template>

<script lang="ts">
  // 手动合并外部 scroll，避免覆盖拖拽列宽。
  export default { inheritAttrs: false };
</script>

<script lang="ts" setup>
  import {
    computed,
    nextTick,
    onMounted,
    onUnmounted,
    ref,
    useAttrs,
    watch,
  } from 'vue';
  import { useI18n } from 'vue-i18n';
  import * as t from '@/components/table';

  const { t: translate } = useI18n();

  interface propsAttr {
    tblRef: t.tableRef;
    bordered?: boolean;
    size?: string;
    isAll?: boolean;
  }

  const props = withDefaults(defineProps<propsAttr>(), {
    size: 'default',
    bordered: true,
  });

  const defaultColWidth = 150;
  const colWidth = (w: any) => {
    const n = Number(w); // 兼容 '120' 这类字符串写法
    return Number.isFinite(n) && n > 0 ? n : defaultColWidth;
  };
  // 仅对启用拖拽的表格复制列定义，避免渲染期间修改父组件。
  const isResizable = computed(() => props.tblRef.resizable === true);
  const renderCols = computed(() =>
    isResizable.value
      ? (props.tblRef.col as any[]).map((col, idx) => ({
          ...col,
          resizable: true,
          width: colWidth(col.width),
          __idx: idx, // 拖拽回写时用来找回父组件的原列
        }))
      : (props.tblRef.col as any[]),
  );

  const handleResizeColumn = (w: number, col: any) => {
    const origin = (props.tblRef.col as any[])[col?.__idx];
    if (origin) origin.width = w;
    else if (col) col.width = w;
    fillCellTitles(); // 放宽/收窄后截断状态会变，重新挂提示
  };

  const tableEl = ref<any>(null);

  // 只给截断的单元格添加悬停提示。
  const fillCellTitles = () => {
    nextTick(() => {
      const root = tableEl.value?.$el as HTMLElement | undefined;
      root?.querySelectorAll('.ant-table-tbody td').forEach((el) => {
        const td = el as HTMLElement;
        if (td.scrollWidth > td.clientWidth) {
          td.setAttribute('title', (td.textContent || '').trim());
        } else {
          td.removeAttribute('title');
        }
      });
    });
  };

  watch(() => props.tblRef.data, fillCellTitles);

  // 使用列宽之和，防止长文本撑开已拖窄的列。
  const scrollX = computed(() =>
    renderCols.value.reduce(
      (sum, col: any) => sum + (Number(col.width) || defaultColWidth),
      0,
    ),
  );

  const attrs = useAttrs();

  const restAttrs = computed(() => {
    const rest = { ...(attrs as any) };
    delete rest.scroll;
    return rest;
  });

  const tableScroll = computed(() => {
    const outer = (attrs.scroll as any) || {};
    return isResizable.value ? { ...outer, x: scrollX.value } : outer;
  });

  let pollTimer: ReturnType<typeof setInterval> | undefined;

  const pagination = computed<any>(() =>
    props.tblRef.hidePagination
      ? false
      : {
          total: props.tblRef.pageCount,
          showTotal: (total: number) =>
            translate('common.count', { count: total }),
          position: ['bottomLeft'],
          showSizeChanger: true,
          showQuickJumper: true,
          pageSizeOptions: ['10', '20', '50', '100'],
          current: pNumber.value,
          pageSize: pSize.value,
        },
  );

  const loading = ref(true);

  const pSize = ref(10);

  const pNumber = ref(1);

  const loadFailed = ref(false);
  let requestId = 0;
  const load = async (filters?: unknown) => {
    const { fn, isloop, expr } = props.tblRef;
    if (!fn) return;
    const id = ++requestId;
    loadFailed.value = false;
    loading.value = !props.isAll && !isloop;
    try {
      await fn({
        expr,
        current: pNumber.value,
        pageSize: pSize.value,
        filters,
      });
    } catch {
      if (id === requestId) loadFailed.value = true;
    } finally {
      if (id === requestId) loading.value = false;
    }
  };
  const currentPage = (
    page: { current: number; pageSize: number },
    filters?: unknown,
  ) => {
    pNumber.value = page.pageSize === pSize.value ? page.current : 1;
    pSize.value = page.pageSize;
    return load(filters);
  };
  const manual = (reset = false) => {
    if (reset) pNumber.value = 1;
    return load();
  };
  onUnmounted(() => clearInterval(pollTimer));

  onMounted(() => {
    loading.value =
      !props.isAll &&
      props.tblRef.fn !== undefined &&
      props.tblRef.data.length === 0;
    nextTick(() => {
      pSize.value = props.tblRef.defaultPageSize ?? pSize.value;
      manual();
    });
    fillCellTitles();
    if (props.tblRef.isloop)
      pollTimer = setInterval(() => {
        if (!document.hidden) manual();
      }, 5000);
  });

  defineExpose({
    manual,
  });
</script>

<style scoped>
  /* 仅工单相关表格（tblRef.resizable === true）：拖窄后内容溢出就截断（配省略号），
   而不是把列顶回去；表宽布局由 a-table 的 table-layout="fixed" 保证。
   注意类落在 a-table 的根节点 .ant-table-wrapper 上。 */
  .ant-table-wrapper.tbl-fixed :deep(.ant-table-tbody > tr > td) {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* antd 会给表格内联 min-width:100%：列宽之和小于容器时表格被拉宽，多出的宽度会被
   摊到各列上，拖动又被抵消。这里取消拉伸，列宽严格等于所设值（表格右侧可能留白）。 */
  .ant-table-wrapper.tbl-fixed :deep(.ant-table-content > table),
  .ant-table-wrapper.tbl-fixed :deep(.ant-table-header > table),
  .ant-table-wrapper.tbl-fixed :deep(.ant-table-body > table) {
    min-width: 0 !important;
  }
</style>
