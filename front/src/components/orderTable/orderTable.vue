<template>
  <div ref="container" class="order-list">
    <a-card class="order-panel">
      <OrderTableSearch
        ref="filters"
        :audit="!mine && !props.disabledBtn"
        :record="props.disabledBtn"
        :initial-expr="initialExpr"
        :narrow="width <= 780"
        :sources="sources"
        :engines="engines"
        @search="search"
      />
      <a-alert
        v-if="failed"
        type="error"
        show-icon
        :message="t('order.mine.failed')"
      >
        <template #action
          ><a-button size="small" @click="reconnect">{{
            t('common.bash.sourceRanking.retry')
          }}</a-button></template
        >
      </a-alert>
      <c-table
        ref="tbl"
        :tbl-ref="tblRef"
        :size="props.size"
        :bordered="false"
        :expanded-row-keys="expandedRowKeys"
        @expanded-rows-change="onExpandedRowsChange"
      >
        <template #emptyText>
          <a-skeleton
            v-if="!received && !failed"
            active
            :title="false"
            :paragraph="{ rows: 3 }"
          />
          <div v-else-if="!failed" class="empty-orders" role="status">
            <FileSearchOutlined v-if="filtered" aria-hidden="true" />
            <FileTextOutlined v-else aria-hidden="true" />
            <strong>{{
              t(filtered ? 'order.mine.noMatches' : 'order.mine.noOrders')
            }}</strong>
            <a-button v-if="filtered" @click="filters?.reset()">{{
              t('order.mine.clear')
            }}</a-button>
            <a-button v-else-if="mine" @click="newOrder"
              ><template #icon><PlusOutlined /></template
              >{{ t('common.home.newOrder') }}</a-button
            >
          </div>
        </template>
        <template #bodyCell="{ column, record }">
          <template v-if="compact || column.dataIndex === 'text'">
            <div class="subject">
              <strong :title="record.text">{{ record.text || '—' }}</strong>
              <span class="secondary"
                >{{
                  record.isProject
                    ? t('order.mine.project')
                    : t('order.mine.id')
                }}
                {{ record.work_id
                }}<template v-if="record.isProject">
                  ·
                  {{
                    t('common.count', { count: record.children.length })
                  }}</template
                ></span
              >
            </div>
          </template>
          <div
            v-if="compact || column.dataIndex === 'source'"
            class="order-source"
          >
            <span :title="record.source">{{
              record.source || (record.isProject ? t('order.mine.multi') : '—')
            }}</span>
            <span v-if="record.change_engine" class="secondary">{{
              record.change_engine
            }}</span>
          </div>
          <template v-if="compact || column.dataIndex === 'type'">
            <span>{{
              record.isProject && !record.change_category
                ? t('order.mine.mixed')
                : record.change_category
                  ? $t(`order.change.${record.change_category}`)
                  : record.type === 0
                    ? 'DDL'
                    : 'DML'
            }}</span>
            <span
              v-if="record.change_operation"
              class="secondary change-operation"
              :title="record.change_operation"
              >{{ record.change_operation }}</span
            >
          </template>
          <RiskSummary
            v-if="compact || column.dataIndex === 'risk_level'"
            :review="record"
            compact
          />
          <div
            v-if="!mine && (compact || column.dataIndex === 'username')"
            class="submitter"
          >
            <span :title="record.real_name || record.username">{{
              record.real_name || record.username || '—'
            }}</span>
            <span
              class="secondary"
              v-if="record.real_name && record.real_name !== record.username"
              :title="record.username"
              >{{ record.username }}</span
            >
          </div>
          <div v-if="compact || column.dataIndex === 'date'" class="order-date">
            {{ record.date }}
            <span
              v-if="record.delay"
              class="secondary"
              :title="record.production_approver ? productionTiming(record) : schedule(record.delay)"
              >{{ record.production_approver ? productionTiming(record) : schedule(record.delay) }}</span
            >
          </div>
          <template v-if="compact || column.dataIndex === 'status'">
            <state-tags
              :state="record.status"
              :needs-dba-input="record.needs_dba_input"
              :sql-ready="record.sql_ready"
              :queue-state="record.queue_state"
              :queue-reason="record.queue_reason"
            ></state-tags>
            <span
              v-if="record.assigned && !record.test_exempt"
              class="secondary"
              :title="record.assigned"
              >{{ record.production_approver ? '执行管理员' : t('order.profile.auditor') }}: {{ record.assigned }}</span
            >
            <a-tag
              v-if="shouldShowDBAStatus(record)"
              :color="dbaStatusMeta(record.dba_approval_status).color"
            >
              {{ $t(dbaStatusMeta(record.dba_approval_status).textKey) }}
            </a-tag>
          </template>
          <template v-if="compact || column.dataIndex === 'action'">
            <a-space v-if="!record.isProject">
              <a-button type="link" size="small" @click="profile(record)"
                >{{ t('order.mine.details') }}
              </a-button>
              <a-button
                v-if="
                  !props.disabledBtn &&
                  !record.needs_dba_input &&
                  record.status === OrderState.PROCESS &&
                  record.delay !== 'none'
                "
                size="small"
                @click="delay.openSchedule(record.work_id, !!record.production_approver)"
                >{{ $t(record.production_approver ? 'order.terminate' : 'order.delay') }}</a-button
              >
            </a-space>
            <a-button
              v-else
              type="link"
              :aria-expanded="isProjectExpanded(record)"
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
  import RiskSummary from '@/components/orderProfile/riskSummary.vue';
  import StateTags from './stateTags.vue';
  import OrderTableSearch from './orderTableSearch.vue';
  import {
    FileSearchOutlined,
    FileTextOutlined,
    PlusOutlined,
  } from '@ant-design/icons-vue';
  import { useRoute, useRouter } from 'vue-router';
  import { computed, onMounted, reactive, ref } from 'vue';
  import { checkUri, type OrderExpr } from '@/apis/orderPostApis';
  import { orderListFilters } from '@/lib/orderListFilters';
  import { OrderTableData, OrderState } from '@/types';
  import { useUserStore, useOrderStore, useMenuStore } from '@/store';
  import { useI18n } from 'vue-i18n';
  import { tableRef } from '@/components/table';
  import type { TableColumnsType } from 'ant-design-vue';
  import { useElementSize, useWebSocket } from '@vueuse/core';
  import { checkSchema } from '@/lib';
  import { dbaStatusMeta, shouldShowDBAStatus } from '@/lib/dba';
  import Profile from '@/components/orderProfile/index.vue';
  import Delay from './delay.vue';
  import { getEngines } from '@/apis/engines';
  import { querySourceList } from '@/apis/source';

  interface propsAttr {
    size?: string;
    disabledBtn?: boolean;
  }

  const props = withDefaults(defineProps<propsAttr>(), {
    size: 'default',
    disabledBtn: false,
  });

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

  const mine = route.params.tp === 'common' && !props.disabledBtn;
  const compact = computed(() => width.value > 0 && width.value < 960);
  const sources = ref<{ value: string }[]>([]);
  const engines = ref<{ value: string }[]>([]);
  const received = ref(false);
  const failed = ref(false);
  const router = useRouter();
  const menu = useMenuStore();
  const filters = ref<InstanceType<typeof OrderTableSearch>>();
  const newOrder = () => {
    menu.CHANGE_ACTIVE_TABS('change');
    router.push('/apply/list');
  };
  const search = (value: OrderExpr) => {
    received.value = false;
    tblRef.expr = value;
    expandedRowKeys.value = [];
    tbl.value.manual(true);
  };
  const filtered = computed(() => {
    const expr: OrderExpr = tblRef.expr;
    return Boolean(
      expr.username ||
      expr.work_id ||
      expr.text ||
      expr.status !== 8 ||
      expr.type !== 2 ||
      expr.picker?.length ||
      expr.source ||
      expr.risk_level ||
      expr.change_engine,
    );
  });
  const reconnect = () => {
    failed.value = false;
    tblRef.websocket?.open();
  };
  const productionTiming = (row: { queue_after?: string; queue_actor?: string; status: number }) => {
    if (row.queue_after) return `${row.queue_after}（服务器时间）`;
    if (row.queue_actor) return `执行人：${row.queue_actor}`;
    return row.status === 5 ? '等待系统管理员安排' : '';
  };
  const schedule = (value: string) => {
    if (value === 'none') return t('order.table.delay');
    if (value === 'manual') return t('order.exec.manual');
    if (value === 'handled') return t('order.exec.handled');
    if (value) return t('order.mine.scheduled', { time: value });
    return value;
  };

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
          source: r.source,
          username: r.username,
          real_name: r.real_name,
          type: r.type,
          change_engine: r.change_engine,
          change_category: r.change_category,
          change_operation: r.change_operation,
          risk_level: 0,
          test_exempt: true,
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
      if (p.source !== r.source) p.source = '';
      p.risk_level = Math.max(p.risk_level, r.risk_level || 0);
      p.test_exempt = p.test_exempt && r.test_exempt;
      if (p.change_engine !== r.change_engine)
        p.change_engine = t('order.mine.engines');
      if (p.change_category !== r.change_category) p.change_category = '';
      if (p.change_operation !== r.change_operation) p.change_operation = '';
      // 只要还有子工单待审，项目行整体显示为「审核中」
      if (r.status === OrderState.AUDIT) p.status = OrderState.AUDIT;
      // 项目行只要包含一条 DBA 特批工单，就保留特批状态，避免折叠后丢失硬底线提示
      if (r.requires_dba_approval) {
        if (!p.requires_dba_approval || r.dba_approval_status === 'pending')
          p.dba_approval_status = r.dba_approval_status;
        p.requires_dba_approval = true;
      }
      p.children.push({ ...r, key: r.work_id });
    }
    return out;
  };

  const cols: TableColumnsType = [
    { title: t('order.mine.subject'), dataIndex: 'text', width: 194 },
    { title: t('common.table.source'), dataIndex: 'source', width: 122 },
    { title: t('order.change.type'), dataIndex: 'type', width: 126 },
    { title: t('order.risk.title'), dataIndex: 'risk_level', width: 94 },
    { title: t('common.table.state'), dataIndex: 'status', width: 116 },
    ...(!mine
      ? [
          {
            title: t('common.table.post.user'),
            dataIndex: 'username',
            width: 122,
          },
        ]
      : []),
    { title: t('order.mine.submitted'), dataIndex: 'date', width: 158 },
    { title: t('order.mine.action'), dataIndex: 'action', width: 146 },
  ];
  const tblRef = reactive<tableRef>({
    get col() {
      return compact.value ? [{ dataIndex: 'summary' }] : cols;
    },
    data: [] as OrderTableData[],
    pageCount: 0,
    // 工单列表：固定列宽 + 可拖拽，超长内容截断悬停看全文
    get resizable() {
      return !compact.value;
    },
    defaultPageSize: 20,
    expr: { ...initialExpr },
    isloop: true,
    websocket: useWebSocket(
      `${checkSchema()}${checkUri(route.params.tp as string)}`,
      {
        autoReconnect: {
          retries: 3,
          onFailed: () => {
            failed.value = true;
          },
        },
        protocols: [userStore.account.token],
        onConnected: () => tbl.value?.manual(),
        onMessage: (_e, event) => {
          const payload = JSON.parse(event.data);
          received.value = true;
          failed.value = false;
          tblRef.data = groupByProject(payload.payload.data);
          tblRef.pageCount = payload.payload.page;
        },
      },
    ),
    fn: async (params: any) => {
      tblRef.websocket?.send(JSON.stringify(params), false);
    },
  });

  const profile = (record: OrderTableData) => {
    orderStore.ORDER_STORE(record);
    visible.value = true;
  };

  const onClose = () => {
    visible.value = false;
  };

  onMounted(async () => {
    await Promise.allSettled([
      !props.disabledBtn &&
        querySourceList('all').then(({ data }) => {
          if (Array.isArray(data.payload))
            sources.value = data.payload.map(({ source }) => ({
              value: source,
            }));
        }),
      getEngines().then(({ data }) => {
        if (data.code === 1200)
          engines.value = data.payload.map(({ name }) => ({ value: name }));
      }),
    ]);
  });
</script>

<style scoped>
  .order-list {
    container: orders / inline-size;
  }
  .order-panel {
    border-radius: 12px;
    box-shadow: none;
  }
  .order-panel :deep(.ant-table-container) {
    border-radius: 0 0 12px 12px;
    overflow: clip;
  }
  .order-panel :deep(.ant-card-body) {
    padding: 0;
  }
  .order-panel :deep(.ant-table-thead th) {
    padding: 12px 16px;
    color: var(--ui-text-muted);
    background: var(--ui-surface-2);
    border-top: 1px solid var(--ui-border);
    border-radius: 0 !important;
  }
  .order-panel :deep(.ant-table-wrapper.tbl-fixed .ant-table-content > table) {
    min-width: 100% !important;
  }
  .order-panel :deep(.ant-table-tbody .ant-table-row td) {
    padding: 12px 16px;
    color: var(--ui-text);
  }
  .order-panel :deep(.ant-table-tbody tr:last-child td) {
    border-bottom: 0;
  }
  .order-panel :deep(.ant-table-placeholder > td) {
    white-space: normal;
    border-radius: 0 0 12px 12px;
  }
  .order-panel :deep(.ant-pagination) {
    padding: 0 16px;
    flex-wrap: wrap;
    gap: 4px;
  }
  .order-panel :deep(.ant-btn-link) {
    color: var(--ui-focus);
    font-weight: 500;
  }
  .order-panel :deep(.ant-btn-link:hover) {
    background: var(--ui-accent-soft);
  }
  .order-panel :deep(.ant-table-row .ant-space) {
    flex-wrap: wrap;
  }
  .order-panel :deep(.ant-table-row .ant-tag) {
    max-width: 100%;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .order-panel :deep(.ant-table-row-expand-icon) {
    float: left;
    margin-top: 4px;
  }
  .order-panel :deep(.ant-table-row-expand-icon-spaced) {
    display: none;
  }
  .subject {
    overflow: hidden;
  }
  .subject strong,
  .submitter > span,
  .order-source > span,
  .secondary {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .subject strong {
    font-weight: 600;
  }
  .secondary {
    color: var(--ui-text-muted);
    font-size: 13px;
    margin-top: 2px;
  }
  .order-panel :deep(.ant-table-row .ant-btn-link) {
    min-height: 28px;
  }
  .order-date .secondary {
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .empty-orders {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 12px;
    padding: 40px 8px 44px;
  }
  .empty-orders > .anticon {
    font-size: 36px;
    color: var(--ui-text-muted);
  }
  .empty-orders strong {
    font-size: 16px;
    color: var(--ui-text);
    font-weight: 500;
  }
  .empty-orders .ant-btn {
    color: var(--ui-focus);
    margin-top: 4px;
  }
  @container orders (max-width:1200px) {
    .order-panel :deep(.ant-table-thead th),
    .order-panel :deep(.ant-table-tbody .ant-table-row td) {
      padding-inline: 10px;
    }
    .order-date {
      font-size: 13px;
    }

    .order-panel :deep(.ant-table-row .ant-tag) {
      margin-inline-end: 0;
    }
  }
  @container orders (max-width:959px) {
    .order-panel :deep(.ant-table-content > table) {
      width: 100% !important;
      table-layout: fixed !important;
    }
    .order-panel :deep(.ant-table-thead) {
      display: none;
    }
    .order-panel :deep(.ant-table-tbody .ant-table-row td) {
      padding-inline: 16px;
      white-space: normal;
      overflow-wrap: anywhere;
      line-height: 1.8;
      border-top: 1px solid var(--ui-border);
      border-bottom: 0;
    }
    .order-panel :deep(.ant-table-placeholder td) {
      border-top: 1px solid var(--ui-border);
    }
    .order-panel :deep(.ant-table-row .ant-btn) {
      height: 36px;
    }
    .order-panel :deep(.ant-table-row .ant-space),
    .project-toggle {
      float: right;
    }
    .order-panel :deep(.ant-table-row .ant-tag) {
      margin-inline: 8px 0;
    }
    .order-panel :deep(.ant-table-row-indent) {
      float: left;
    }
    .order-panel :deep(.ant-table-tbody .ant-table-row-level-1 td) {
      padding-inline-start: 32px;
    }
    .order-panel :deep(.ant-table-row-level-1 .ant-table-row-indent) {
      display: none;
    }
    .subject {
      margin-bottom: 6px;
    }
    .subject strong {
      font-size: 15px;
    }
    .submitter > span,
    .order-source > span,
    .secondary {
      display: inline;
      margin-inline-end: 8px;
    }
    .change-operation {
      margin-inline: 8px 0;
    }
    .submitter {
      font-size: 13px;
      color: var(--ui-text-muted);
    }
    .order-source,
    .order-date {
      overflow-wrap: anywhere;
    }
    .order-date {
      margin: 4px 0;
      color: var(--ui-text-muted);
      font-size: 13px;
    }
    .order-date .secondary {
      margin-inline-start: 8px;
    }
    .order-panel :deep(.ant-table-row .order-date + .ant-tag) {
      margin-inline-start: 0;
    }
    .order-panel :deep(.ant-table-row .ant-tag + .secondary) {
      margin-inline-start: 8px;
    }
  }

  /* 列多且都是短内容，换行会让行高翻倍；统一不换行，超出宽度时表格内部横向滚动 */
  :deep(.ant-table-thead th),
  :deep(.ant-table-tbody td) {
    white-space: nowrap;
  }
</style>
