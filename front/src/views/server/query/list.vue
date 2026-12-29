<template>
  <div ref="container">
    <PageHeader v-if="!props.isRecord" :title="title.title"></PageHeader>
    <a-card :bordered="!props.isRecord" class="query-requests">
      <QuerySearch
        :key="route.fullPath"
        :initial-expr="initialExpr"
        @search="
          (exp) => {
            pendingOrder = '';
            tblRef.expr = exp;
            tbl.manual(true);
          }
        "
      ></QuerySearch>
      <a-alert
        v-if="failed"
        type="error"
        show-icon
        :message="t('order.mine.failed')"
        ><template #action
          ><a-button @click="reconnect">{{
            t('common.bash.sourceRanking.retry')
          }}</a-button></template
        ></a-alert
      >
      <c-table
        :bordered="false"
        :scroll="{ x: 840 }"
        ref="tbl"
        :tbl-ref="tblRef"
        :size="props.size"
      >
        <template #bodyCell="{ column, text, record }">
          <template v-if="column.dataIndex === 'action'">
            <a-space>
              <template v-if="record.status === 2 && !props.isRecord">
                <a-popconfirm
                  :title="$t('order.query.audit.end.tips')"
                  @confirm="
                    () =>
                      queryStopOrder(record.work_id).then(() => tbl.manual())
                  "
                >
                  <a-button size="small" danger>{{ $t('order.end') }}</a-button>
                </a-popconfirm>
              </template>

              <a-button
                size="small"
                type="primary"
                @click="() => profile.profile(record)"
              >
                {{ $t('common.profile') }}</a-button
              >
            </a-space>
          </template>
          <template v-if="column.dataIndex === 'status'">
            <a-tag :color="StateQueryUsage(text).color">
              <template #icon>
                <component
                  :is="StateQueryUsage(text).icon"
                  :spin="StateQueryUsage(text).color === '#408B9B'"
                />
              </template>
              {{ StateQueryUsage(text).title }}
            </a-tag>
          </template>
          <template v-if="column.dataIndex === 'export'">
            <span>{{ text === 0 ? $t('common.no') : $t('common.yes') }}</span>
          </template>
        </template>
      </c-table>
    </a-card>
    <QueryProfile ref="profile" :width="width" />
  </div>
</template>

<script lang="ts" setup>
  import { IQueryListResp, QueryParams, queryStopOrder } from '@/apis/query';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import QueryProfile from '@/components/queryProfile/queryProfile.vue';
  import { COMMON_URI } from '@/config/request';
  import { checkSchema, StateQueryUsage } from '@/lib';
  import QuerySearch from './querySearch.vue';
  import { computed, reactive, ref, watch } from 'vue';
  import { useRoute } from 'vue-router';
  import { queryListFilters } from '@/lib/orderListFilters';
  import { useI18n } from 'vue-i18n';
  import { tableRef } from '@/components/table';
  import { useElementSize, useWebSocket } from '@vueuse/core';
  import { useUserStore } from '@/store';
  const failed = ref(false);
  const reconnect = () => {
    failed.value = false;
    tblRef.websocket?.open();
  };

  interface propsAttr {
    isRecord?: boolean;
    size?: string;
  }

  const props = withDefaults(defineProps<propsAttr>(), {
    isRecord: false,
    size: 'default',
  });

  const { t } = useI18n();

  const userStore = useUserStore();
  const route = useRoute();
  const isMine = computed(
    () => !props.isRecord && route.query.scope === 'mine',
  );
  const initialExpr = computed(() => queryListFilters(route.query));

  const profile = ref();
  // Open a deep-linked order only after it appears in the user's own results.
  // The socket refreshes periodically; never reopen a drawer the user closed.
  const pendingOrder = ref(initialExpr.value.work_id);

  const tbl = ref();

  const container = ref<HTMLElement>();
  const { width } = useElementSize(container);

  const tblRef = reactive<tableRef>({
    col: [
      {
        title: t('order.query.table.work_id'),
        dataIndex: 'work_id',
      },
      {
        title: t('order.query.table.username'),
        dataIndex: 'username',
      },
      {
        title: t('order.query.table.real_name'),
        dataIndex: 'real_name',
      },
      {
        title: t('order.query.table.time'),
        dataIndex: 'date',
      },
      {
        title: t('order.query.table.export'),
        dataIndex: 'export',
      },
      {
        title: t('order.query.table.status'),
        dataIndex: 'status',
      },
      {
        title: t('common.action'),
        dataIndex: 'action',
        width: 150,
      },
    ],
    data: [] as IQueryListResp[],
    pageCount: 0,
    defaultPageSize: 20,
    isloop: true,
    expr: { ...initialExpr.value },
    websocket: useWebSocket(
      computed(
        () =>
          `${checkSchema()}${COMMON_URI}/audit/query/list?tp=${props.isRecord ? 'record' : isMine.value ? 'mine' : 'order'}`,
      ),
      {
        autoReconnect: {
          retries: 3,
          delay: 1000,
          onFailed() {
            failed.value = true;
          },
        },
        protocols: [userStore.account.token],
        // 挂载时那次查询可能早于 socket 打开而被丢弃，连接成功后再补发一次，
        // 否则页面会一直停在「暂无数据」。
        onConnected: () => {
          failed.value = false;
          tbl.value?.manual();
        },
        onMessage: (_e, event) => {
          let payload = JSON.parse(event.data);
          tblRef.data = payload.payload.data || [];
          tblRef.pageCount = payload.payload.page;
          if (pendingOrder.value && isMine.value) {
            const order = tblRef.data.find(
              (row) =>
                row.work_id === pendingOrder.value &&
                row.username === userStore.account.user,
            );
            if (order && profile.value) {
              pendingOrder.value = '';
              profile.value.profile(order);
            }
          }
        },
      },
    ),
    fn: async (expr: QueryParams) => {
      tblRef.websocket?.send(JSON.stringify(expr), false);
    },
  });

  watch(initialExpr, (expr) => {
    pendingOrder.value = expr.work_id;
    tblRef.expr = { ...expr };
    tbl.value?.manual(true);
  });
  const title = computed(() => ({
    title: isMine.value ? t('common.bash.self.query') : t('order.query.title'),
  }));
</script>
