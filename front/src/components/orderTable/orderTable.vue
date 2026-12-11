<template>
  <div ref="container">
    <a-card>
      <order-table-search
        ref="search"
        :initial-expr="initialExpr"
        @search="
          (exp) => {
            tblRef.expr = exp;
            tbl.manual(true);
          }
        "
      >
      </order-table-search>
      <c-table
        ref="tbl"
        :tbl-ref="tblRef"
        :size="props.size"
        :expanded-row-keys="expandedRowKeys"
        @expanded-rows-change="onExpandedRowsChange"
      >
        <template #bodyCell="{ column, text, record }">
          <template v-if="column.dataIndex === 'type'">
            <span>{{ text === 0 ? 'DDL' : 'DML' }}</span>
          </template>
          <template v-if="column.dataIndex === 'assigned'">
            <a-tag
              v-for="i in (text || '').split(',').filter(Boolean)"
              :key="i"
              >{{ i }}</a-tag
            >
          </template>
          <template v-if="column.dataIndex === 'delay'">{{
            text === 'none'
              ? $t('order.table.delay')
              : text === 'manual'
                ? $t('order.exec.manual')
                : text === 'handled'
                  ? $t('order.exec.handled')
                  : text
          }}</template>
          <template v-if="column.dataIndex === 'status'">
            <state-tags
              :state="text"
              :needs-dba-input="record.needs_dba_input"
              :sql-ready="record.sql_ready"
              :queue-state="record.queue_state"
              :queue-reason="record.queue_reason"
            ></state-tags>
          </template>
          <template v-if="column.dataIndex === 'dba_approval_status'">
            <a-tag
              v-if="shouldShowDBAStatus(record)"
              :color="dbaStatusMeta(record.dba_approval_status).color"
            >
              {{ $t(dbaStatusMeta(record.dba_approval_status).textKey) }}
            </a-tag>
            <span v-else>—</span>
          </template>
          <template v-if="column.dataIndex === 'action'">
            <a-space v-if="!record.isProject">
              <a-button type="primary" size="small" @click="profile(record)"
                >{{ $t('common.profile') }}
              </a-button>
              <a-button
                v-if="
                  !props.disabledBtn &&
                  !record.needs_dba_input &&
                  record.status === OrderState.PROCESS &&
                  record.delay !== 'none'
                "
                size="small"
                @click="delay.openSchedule(record.work_id)"
                >{{ $t('order.delay') }}</a-button
              >
            </a-space>
            <a-button
              v-else
              type="primary"
              size="small"
              class="project-toggle"
              @click.stop="toggleProject(record)"
            >
              {{
                $t(isProjectExpanded(record) ? 'common.pick' : 'common.unfold')
              }}
            </a-button>
          </template>
        </template>
      </c-table>
    </a-card>
    <Profile
      :open="visible"
      :width="width"
      @close="onClose"
      @close-drawer="() => (visible = false)"
    />
    <Delay ref="delay" />
  </div>
</template>

<script lang="ts" setup>
  import StateTags from './stateTags.vue';
  import OrderTableSearch from './orderTableSearch.vue';
  import { useRoute } from 'vue-router';
  import { onMounted, reactive, ref } from 'vue';
  import { checkUri } from '@/apis/orderPostApis';
  import { orderListFilters } from '@/lib/orderListFilters';
  import { OrderTableData, OrderState } from '@/types';
  import { useUserStore, useOrderStore } from '@/store';
  import { useI18n } from 'vue-i18n';
  import { tableRef } from '@/components/table';
  import type { TableColumnsType } from 'ant-design-vue';
  import { useElementSize, useWebSocket } from '@vueuse/core';
  import { checkSchema } from '@/lib';
  import { dbaStatusMeta, shouldShowDBAStatus } from '@/lib/dba';
  import Profile from '@/components/orderProfile/index.vue';
  import Delay from './delay.vue';
  import { ISource, querySourceList } from '@/apis/source';

  interface propsAttr {
    size?: string;
    disabledBtn?: boolean;
  }

  const props = withDefaults(defineProps<propsAttr>(), {
    size: 'default',
    disabledBtn: false,
  });

  const search = ref();

  const delay = ref();

  const { t } = useI18n();

  const container = ref();

  const route = useRoute();
  const initialExpr = orderListFilters(route.query);

  const visible = ref<boolean>(false);

  const { width } = useElementSize(container);

  const userStore = useUserStore();
  const orderStore = useOrderStore();

  const tbl = ref();

  // 项目行的展开状态由动作列开关与表格行点击共同维护，文案随状态切换。
  const expandedRowKeys = ref<string[]>([]);
  const isProjectExpanded = (record: any) =>
    expandedRowKeys.value.includes(record.key);
  const toggleProject = (record: any) => {
    const key = String(record.key);
    const keys = new Set(expandedRowKeys.value);
    keys.has(key) ? keys.delete(key) : keys.add(key);
    expandedRowKeys.value = [...keys];
  };
  const onExpandedRowsChange = (keys: readonly (string | number)[]) => {
    expandedRowKeys.value = keys.map(String);
  };

  const isAudit = ref('');

  // 项目级工单：同批次(batch_id)的子工单折叠为一个项目行，展开后逐条审核；
  // 普通单工单（batch_id 为空）保持原样。children 由 a-table 自动渲染成可展开的树。
  const groupByProject = (rows: OrderTableData[]): any[] => {
    const projects = new Map<string, any>();
    const out: any[] = [];
    for (const r of rows || []) {
      const bid = r.batch_id;
      if (!bid) {
        out.push({ ...r, key: r.work_id });
        continue;
      }
      let p = projects.get(bid);
      if (!p) {
        p = {
          key: 'batch-' + bid,
          isProject: true,
          batch_id: bid,
          work_id: bid,
          text: r.text,
          username: r.username,
          real_name: r.real_name,
          type: r.type,
          date: r.date,
          status: r.status,
          requires_dba_approval: r.requires_dba_approval,
          dba_approval_status: r.dba_approval_status,
          assigned: '',
          delay: '',
          children: [],
        };
        projects.set(bid, p);
        out.push(p);
      }
      // 只要还有子工单待审，项目行整体显示为「审核中」
      if (r.status === OrderState.AUDIT) p.status = OrderState.AUDIT;
      // 项目行只要包含一条 DBA 特批工单，就保留特批状态，避免折叠后丢失硬底线提示
      if (r.requires_dba_approval) p.requires_dba_approval = true;
      p.children.push({ ...r, key: r.work_id });
    }
    projects.forEach(
      (p) => (p.text = `${p.text}（共 ${p.children.length} 条）`),
    );
    return out;
  };

  // 列宽可拖拽由 c-table 统一开启（见 components/table/table.vue），这里只定义列与初始宽度
  const cols: TableColumnsType = [
    {
      title: t('common.table.work_id'),
      dataIndex: 'work_id',
      width: 110,
      fixed: 'left', // 列多需要横向滚动，编号固定在左侧便于对照
    },
    {
      title: t('common.table.source'),
      dataIndex: 'source',
      width: 130,
      filters: [] as any[], // 选项来自 querySourceList('all')，见 onMounted
      filterMultiple: false,
    },
    {
      title: t('common.table.remark'),
      dataIndex: 'text',
      width: 220,
      ellipsis: true,
    },
    {
      title: t('common.table.type'),
      dataIndex: 'type',
      width: 90,
      filters: [
        { text: 'DDL', value: 0 },
        { text: 'DML', value: 1 },
      ],
      filterMultiple: false,
    },
    {
      title: t('common.table.post.time'),
      dataIndex: 'date',
      width: 170,
    },
    {
      title: t('common.table.post.user'),
      dataIndex: 'username',
      width: 110,
    },
    {
      title: t('common.table.post.real_name'),
      dataIndex: 'real_name',
      width: 110,
    },
    {
      title: t('order.profile.timing'),
      dataIndex: 'delay',
      width: 140,
    },
    {
      title: t('order.profile.auditor'),
      dataIndex: 'assigned',
      width: 120,
    },
    {
      title: t('order.dba.status'),
      dataIndex: 'dba_approval_status',
      width: 110,
    },
    {
      title: t('common.table.state'),
      dataIndex: 'status',
      width: 110,
      filters: [
        { text: t('order.state.audit'), value: OrderState.AUDIT },
        { text: t('order.state.success'), value: OrderState.SUCCESS },
        { text: t('order.state.reject'), value: OrderState.REJECT },
        { text: t('order.state.process'), value: OrderState.PROCESS },
        { text: t('order.undo'), value: OrderState.Undo },
      ],
      filterMultiple: false,
    },
    {
      title: t('common.action'),
      dataIndex: 'action',
      width: 150,
      fixed: 'right', // 详情/延迟操作固定在右侧，横向滚动时始终可点
    },
  ];

  const tblRef = reactive<tableRef>({
    col: cols,
    data: [] as OrderTableData[],
    pageCount: 0,
    // 工单列表：固定列宽 + 可拖拽，超长内容截断悬停看全文
    resizable: true,
    defaultPageSize: 20,
    expr: { ...initialExpr },
    isloop: true,
    websocket: useWebSocket(
      `${checkSchema()}${checkUri(route.params.tp as string)}`,
      {
        autoReconnect: {
          retries: 3,
        },
        protocols: [userStore.account.token],
        onConnected: () => tbl.value?.manual(),
        onMessage: (e, event) => {
          let payload = JSON.parse(event.data);
          tblRef.data = groupByProject(payload.payload.data);
          tblRef.pageCount = payload.payload.page;
        },
      },
    ),
    fn: async (params: any) => {
      params.expr = applyFilters(tblRef.expr, params.filters);
      tblRef.expr = params.expr;
      tblRef.websocket?.send(JSON.stringify(params));
    },
  });

  // 表头筛选翻译成列表查询已有的 expr 字段（type / status / source），后端按白名单处理
  const applyFilters = (expr: any, filters: any) => {
    const next = { ...(expr || {}) };
    if (filters) {
      if ('type' in filters) next.type = filters.type ? filters.type[0] : 2; // null = 取消筛选
      if ('status' in filters)
        next.status = filters.status ? filters.status[0] : 8;
      if ('source' in filters)
        next.source = filters.source ? filters.source[0] : '';
    }
    return next;
  };

  const profile = (record: OrderTableData) => {
    orderStore.ORDER_STORE(record);
    visible.value = true;
  };

  const onClose = () => {
    visible.value = false;
  };

  onMounted(async () => {
    isAudit.value = route.params.tp as string;
    // 数据源筛选项：tp=all 返回全部数据源
    const { data } = await querySourceList('all');
    const col = (tblRef.col as any[]).find((c) => c.dataIndex === 'source');
    if (col) {
      col.filters = (data.payload as ISource[]).map((s) => ({
        text: s.source,
        value: s.source,
      }));
    }
  });
</script>

<style scoped>
  /* 列多且都是短内容，换行会让行高翻倍；统一不换行，超出宽度时表格内部横向滚动 */
  :deep(.ant-table-thead th),
  :deep(.ant-table-tbody td) {
    white-space: nowrap;
  }

  /* 筛选图标紧贴标题：标题默认 flex:1 会撑满整列，把图标顶到列的最右边 */
  :deep(.ant-table-column-title) {
    flex: none;
  }
  :deep(.ant-table-filter-column) {
    justify-content: flex-start;
  }
  :deep(.ant-table-filter-trigger) {
    margin-left: 4px;
  }

  /* 项目行动作：与「详情」同为 small primary 按钮、同为两字文案，宽度自然一致 */
  :deep(.project-toggle.ant-btn) {
    white-space: nowrap;
  }
</style>
