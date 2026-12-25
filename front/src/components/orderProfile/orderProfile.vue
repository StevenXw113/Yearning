<template>
  <a-spin :spinning="spinning">
    <a-page-header
      :title="$t('order.profile.work_id', { id: order.work_id })"
      :ghost="false"
    >
      <template #extra>
        <a-button
          v-if="canReviewDBA"
          key="dba"
          type="primary"
          danger
          ghost
          @click="turnDBA"
        >
          {{ $t('order.dba.review') }}
        </a-button>
        <template
          v-if="
            route.params.tp === 'audit' && isCurrent > -1 && order.status === 2
          "
        >
          <a-button
            key="2"
            type="primary"
            danger
            ghost
            @click="r.turnState()"
            >{{ $t('order.reject') }}</a-button
          >
          <a-popconfirm
            :title="orderProfileArch.timeline[0]?.production ? '审批通过后转交系统管理员，不会自动执行。确认通过？' : $t('order.agree.tips')"
            :open="condition"
            placement="bottomLeft"
            @confirm="next"
            @open-change="handleVisibleChange"
          >
            <a-button key="1" type="primary" :disabled="approvalDisabled">{{
              $t('order.agree')
            }}</a-button>
          </a-popconfirm>
        </template>
        <template
          v-if="
            route.params.tp === 'common' &&
            (order.status === 2 ||
              (order.test_exempt && order.status === 5 && !order.queue_state))
          "
        >
          <a-popconfirm
            :title="$t('order.undo.tips')"
            placement="bottomLeft"
            @confirm="undoNext"
          >
            <a-button key="1" type="primary" danger ghost>{{
              $t('order.undo')
            }}</a-button>
          </a-popconfirm>
        </template>
        <!-- 人工执行：审批已通过但停在「等待执行」的工单，由相关人点这里落地执行 -->
        <template
          v-if="
            canOperateOrder &&
            preparedForExecution &&
            !queueActive &&
            order.status === 5
          "
        >
          <OperationsExecution
            v-if="order.production_approver && order.approved_until && order.delay === 'manual'"
            :key="order.work_id"
            :target="`工单 ${order.work_id}`"
            :until="order.approved_until"
            :busy="spinning"
            @execute="executeNext"
          />
          <a-popconfirm
            v-else-if="!order.production_approver"
            :title="$t('order.execute.tips')"
            placement="bottomLeft"
            @confirm="executeNext()"
          >
            <a-button key="1" type="primary">{{
              $t('order.execute')
            }}</a-button>
          </a-popconfirm>
        </template>
        <!-- 失败重试：先看预览（失败明细 + 将重跑的剩余语句）再确认，不需要再建一个工单 -->
        <template
          v-if="canOperateOrder && preparedForExecution && order.status === 4"
        >
          <a-button key="2" type="primary" @click="turnRetry">{{
            $t('order.retry')
          }}</a-button>
        </template>
        <!-- 手动标记完成：SQL 已在平台外人工处理（特殊库等场景），由当前审批人/管理员回填状态 -->
        <template
          v-if="
            canOperateOrder &&
            preparedForExecution &&
            !queueActive &&
            !order.test_exempt && !order.risk_snapshot?.production && !order.production_approver &&
            (!order.batch_id || order.status !== 2) &&
            [2, 4, 5].includes(order.status)
          "
        >
          <a-button key="3" @click="turnMark">{{ $t('order.mark') }}</a-button>
        </template>
      </template>

      <RiskSummary v-if="order.risk_level" :review="order" />
      <a-alert
        v-if="order.production_approver && order.approved_until && order.status === 5"
        :type="approvalExpired ? 'warning' : 'info'"
        show-icon
        :message="productionNotice"
      />
      <a-alert
        v-if="revisionNotice"
        type="info"
        show-icon
        :message="revisionNotice"
        style="margin-bottom: 16px"
      />
      <a-row type="flex" justify="center" align="middle">
        <a-col :span="16">
          <a-descriptions :column="2">
            <a-descriptions-item :label="$t('common.table.type')">{{
              order.change_category
                ? $t(`order.change.${order.change_category}`)
                : order.type === 0
                  ? 'DDL'
                  : 'DML'
            }}</a-descriptions-item>
            <a-descriptions-item
              v-if="order.change_engine"
              :label="$t('common.table.db_type')"
              >{{ order.change_engine }}</a-descriptions-item
            >
            <a-descriptions-item
              v-if="order.change_operation"
              :label="$t('order.change.operation')"
              >{{ order.change_operation }}</a-descriptions-item
            >
            <a-descriptions-item :label="$t('common.table.env')"
              >{{ order.idc }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('common.table.source')"
              >{{ order.source }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('common.table.schema')"
              >{{ order.data_base }}
            </a-descriptions-item>
            <a-descriptions-item
              v-if="
                order.type === 0 &&
                (!order.change_engine || order.change_engine === 'MySQL')
              "
              :label="$t('order.ddl.method')"
            >
              {{
                order.ddl_method === 'gh-ost'
                  ? 'gh-ost'
                  : $t('order.ddl.native')
              }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('order.profile.roll')">{{
              order.backup ? $t('common.yes') : $t('common.no')
            }}</a-descriptions-item>
            <a-descriptions-item
              v-if="order.type === 1 && order.tx_mode === 1"
              :label="$t('order.tx')"
            >
              <a-tag color="geekblue">{{ $t('common.yes') }}</a-tag>
            </a-descriptions-item>
            <a-descriptions-item :label="$t('order.profile.exec')">{{
              order.production_approver
                ? productionTiming
                : order.delay === 'manual'
                ? $t('order.exec.manual')
                : order.delay === 'handled'
                  ? $t('order.exec.handled')
                  : order.delay === 'none'
                    ? $t('order.table.delay')
                    : order.delay
            }}</a-descriptions-item>
            <a-descriptions-item
              v-if="!order.test_exempt"
              :label="order.production_approver ? '执行管理员' : $t('order.profile.auditor')"
            >
              <template v-for="i in order.assigned.split(',')" :key="i">
                <a-tag v-if="i !== $t('flow.applicant')" color="#408B9B">{{
                  i
                }}</a-tag>
              </template>
            </a-descriptions-item>
            <a-descriptions-item :label="$t('common.table.remark')">
              <a-typography-paragraph
                :style="ellipsis ? { width: '250px' } : {}"
                :ellipsis="ellipsis ? { tooltip: order.text } : false"
                :content="order.text"
              >
              </a-typography-paragraph>
            </a-descriptions-item>
            <a-descriptions-item
              v-if="order.requires_dba_approval"
              :label="$t('order.dba.status')"
            >
              <a-tag :color="dbaStatusMeta(order.dba_approval_status).color">
                {{ $t(dbaStatusMeta(order.dba_approval_status).textKey) }}
              </a-tag>
            </a-descriptions-item>
            <a-descriptions-item
              v-if="order.requires_dba_approval && order.dba_approver"
              :label="$t('order.dba.approver')"
            >
              {{ order.dba_approver }}
            </a-descriptions-item>
            <a-descriptions-item
              v-if="order.requires_dba_approval && order.dba_approval_time"
              :label="$t('order.dba.time')"
            >
              {{ order.dba_approval_time }}
            </a-descriptions-item>
            <a-descriptions-item
              v-if="order.requires_dba_approval && order.dba_approval_reason"
              :label="$t('order.dba.reason')"
            >
              {{ order.dba_approval_reason }}
            </a-descriptions-item>
          </a-descriptions>
        </a-col>
        <a-col :span="8">
          <a-progress
            :percent="
              order.test_exempt || StateUsage(order.status).isEnd
                ? 100
                : (visibleStep /
                    Math.max(1, orderProfileArch.timeline.length)) *
                  100
            "
            :stroke-width="5"
            :width="150"
            :stroke-color="StateUsage(order.status).color"
            type="circle"
            style="position: relative"
          >
            <template #format>
              <span class="state_color">{{
                order.needs_dba_input && !order.sql_ready && order.status === 5
                  ? $t('order.example.waiting')
                  : StateUsage(order.status).title
              }}</span>
            </template>
          </a-progress>
        </a-col>
      </a-row>

      <template #footer>
        <a-tabs size="small" default-active-key="1">
          <a-tab-pane key="1" :tab="$t('order.profile.profile')">
            <br />
            <a-row :gutter="24">
              <a-col :xs="24" :sm="5">
                <a-card
                  style="height: 300px; overflow: auto"
                  :title="$t('order.profile.progress')"
                  size="small"
                >
                  <Step
                    :current="visibleStep"
                    :step="orderProfileArch.timeline"
                    :status="order.status"
                  >
                  </Step>
                </a-card>
              </a-col>
              <a-col :xs="24" :sm="19">
                <a-spin :spinning="spin" :delay="100">
                  <a-card
                    title="SQL内容"
                    size="small"
                    :body-style="{ padding: 0 }"
                  >
                    <div style="width: 100%">
                      <editor
                        ref="orderEditor"
                        readonly
                        container-id="orderEditor"
                        @get-values="testResults"
                      ></editor>
                      <c-table :tbl-ref="tblRef" size="small"></c-table>
                      <AuditEvidence
                        v-for="(record, index) in tblRef.data"
                        :key="index"
                        :findings="record.findings"
                        :plan="record.plan"
                      />
                    </div>
                  </a-card>
                  <br />
                </a-spin>
              </a-col>
            </a-row>
          </a-tab-pane>

          <a-tab-pane key="2" :tab="$t('order.profile.comment')" force-render>
            <br />
            <a-card size="small">
              <Comment :work-id="order.work_id"></Comment>
            </a-card>
          </a-tab-pane>
          <a-tab-pane key="3" :tab="$t('order.profile.results')">
            <Results :work-id="order.work_id" :status="order.status"></Results>
          </a-tab-pane>

          <a-tab-pane key="4" :tab="$t('order.execution.progress')">
            <br />
            <a-card size="small">
              <ExecutionProgress
                :work-id="order.work_id"
                :initial-status="order.status"
                :initial-method="order.ddl_method"
              />
            </a-card>
          </a-tab-pane>
          <a-tab-pane
            v-if="order.needs_dba_input"
            key="revisions"
            :tab="$t('order.revision.tab')"
          >
            <SQLRevision
              ref="revisionRef"
              :work-id="order.work_id"
              @saved="loadProfile"
            />
          </a-tab-pane>
        </a-tabs>
      </template>
    </a-page-header>
  </a-spin>

  <RejectModal
    ref="r"
    :work-id="order.work_id"
    @spin="() => (spinning = !spinning)"
    @close="() => emit('close')"
  ></RejectModal>

  <MarkModal
    ref="m"
    :work-id="order.work_id"
    :sql-revision="
      order.needs_dba_input ? (order.sql_revision ?? 0) : undefined
    "
    @close="() => emit('close')"
  ></MarkModal>

  <RetryModal
    ref="rw"
    :work-id="order.work_id"
    @close="() => emit('close')"
  ></RetryModal>

  <DBAModal
    ref="dba"
    :work-id="order.work_id"
    :sql-revision="
      order.needs_dba_input ? (order.sql_revision ?? 0) : undefined
    "
    @close="() => emit('close')"
  ></DBAModal>
</template>

<script lang="ts" setup>
  import OperationsExecution from './OperationsExecution.vue';
  import RiskSummary from '@/components/orderProfile/riskSummary.vue';
  import { wsHeartbeat } from '@/socket';
  import RejectModal from './rejectModal.vue';
  import MarkModal from './markModal.vue';
  import RetryModal from './retryModal.vue';
  import DBAModal from './dbaModal.vue';
  import Comment from './comment.vue';
  import Results from './results.vue';
  import Step from '@/components/steps/steps.vue';
  import router from '@/router';
  import ExecutionProgress from './executionProgress.vue';
  import SQLRevision from './sqlRevision.vue';
  import { useI18n } from 'vue-i18n';
  import { useUserStore, useOrderStore, useCommonStore } from '@/store';
  import { computed, reactive, ref, onMounted } from 'vue';
  import { tableRef } from '@/components/table';
  import FetchMixins from '@/mixins/fetch';
  import {
    canReviewDBAApproval,
    isBlockingAuditRecord,
    dbaStatusMeta,
    type DBAApprovalStatus,
  } from '@/lib/dba';
  import { checkSchema, StateUsage } from '@/lib';
  import {
    changeOrderStateUndo,
    checkSQLS,
    executeOrder,
    getNextOrderState,
    SQLTestParams,
  } from '@/apis/orderPostApis';
  import { App } from 'ant-design-vue';
  const { message } = App.useApp();
  import { SQLTesting } from '@/types';
  import AuditEvidence from '../objectInspector/auditEvidence.vue';
  import { useRoute } from 'vue-router';
  import JunoMixin from '@/mixins/juno';
  import { queryTimeline } from '@/apis/source';
  import { useDebounceFn, useWebSocket, useNow, useIntervalFn } from '@vueuse/core';
  import { COMMON_URI } from '@/config/request';
  import editor from '@/components/editor/editor.vue';

  const emit = defineEmits(['close']);
  const { t } = useI18n();
  const revisionRef = ref<InstanceType<typeof SQLRevision>>();

  const spinning = ref(false);

  const { col } = JunoMixin();

  const ellipsis = ref(true);

  const orderEditor = ref();

  const r = ref();

  const sqls = ref('');

  const userStore = useUserStore();
  const orderStore = useOrderStore();
  const commonStore = useCommonStore();

  // SQL 检测结果表（列定义来自 JunoMixin）；不分页，可拖拽列宽
  const tblRef = reactive<tableRef>({
    col: col as any,
    data: [],
    pageCount: 0,
    hidePagination: true,
    resizable: true,
  });

  // 初始禁用：审核人须先点一次「SQL检测」，且没有错误级命中（level===1）才解锁「同意」；
  // 警告/观察级命中不拦提交。
  const enabled = ref(orderStore.order.type !== 2);

  const spin = ref(false);

  const route = useRoute();

  const order = computed(() => orderStore.order);

  const canApproveDBA = ref(false);
  const canOperateOrder = ref(false);
  const canReviewDBA = computed(
    () =>
      (!order.value.needs_dba_input || order.value.sql_ready) &&
      (!order.value.risk_level ||
        order.value.username !== userStore.account.user) &&
      canReviewDBAApproval(
        String(route.params.tp || ''),
        {
          ...order.value,
          dba_approval_status: order.value
            .dba_approval_status as DBAApprovalStatus,
        },
        canApproveDBA.value,
      ),
  );

  const { fetchProfileSQL, orderProfileArch } = FetchMixins();

  const isCurrent = ref(-1);
  const queueActive = computed(() =>
    [
      'queued',
      'sequenced',
      'claimed',
      'running',
      'unknown',
      'cancelling',
    ].includes(order.value.queue_state || ''),
  );
  const now = useNow({ scheduler: (tick) => useIntervalFn(tick, 1000) });
  const visibleStep = computed(() => {
    const o = order.value;
    if (o.production_approver && [3, 5].includes(o.status)) return 2;
    return o.current_step;
  });
  const approvalExpired = computed(() =>
    (order.value.approved_until ?? 0) * 1000 <= now.value.getTime(),
  );
  const productionTiming = computed(() => {
    const o = order.value;
    if (o.queue_after) return `${o.queue_after}（服务器时间）`;
    if (o.queue_actor) return '立即执行';
    return approvalExpired.value ? '审批已过期' : '等待系统管理员安排';
  });
  const productionNotice = computed(() => {
    const o = order.value;
    if (approvalExpired.value) return '审批已过期，不能再派发，请重新提单。';
    if (o.delay !== 'manual') return '旧版自动执行工单已停用，请重新提单。';
    if (queueActive.value) return `${o.queue_actor} 已安排执行。${o.queue_reason || productionTiming.value}`;
    const until = new Date((o.approved_until ?? 0) * 1000).toLocaleString();
    return `${o.production_approver} 已批准，等待系统管理员选择立即执行或定时执行。审批有效至 ${until}。`;
  });
  const preparedForExecution = computed(
    () =>
      (!order.value.requires_dba_approval ||
        order.value.dba_approval_status === 'approved') &&
      (!order.value.needs_dba_input ||
        (order.value.sql_ready &&
          (order.value.sql_revision || 0) > 0 &&
          order.value.sql_approved_revision === order.value.sql_revision)),
  );
  const approvalDisabled = computed(() => {
    if (order.value.needs_dba_input && !order.value.sql_ready) return false;
    if (
      order.value.risk_level &&
      order.value.requires_dba_approval &&
      order.value.dba_approval_status !== 'approved' &&
      order.value.current_step === orderProfileArch.timeline.length - 1
    )
      return true;
    if (
      order.value.needs_dba_input &&
      order.value.sql_prepared_by === userStore.account.user &&
      order.value.current_step === orderProfileArch.timeline.length - 1
    )
      return true;
    return enabled.value;
  });
  const revisionNotice = computed(() => {
    if (!order.value.needs_dba_input || ![2, 5].includes(order.value.status))
      return '';
    if (!order.value.sql_ready)
      return t(
        order.value.status === 5
          ? 'order.example.waiting'
          : 'order.example.review',
      );
    return t(
      preparedForExecution.value
        ? 'order.example.approved'
        : 'order.example.reapproval',
      {
        version: order.value.sql_revision,
      },
    );
  });

  const condition = ref(false);

  const handleVisibleChange = (bool: boolean) => {
    if (approvalDisabled.value) {
      condition.value = false;
      return;
    }
    bool ? (condition.value = true) : (condition.value = false);
  };

  const checkSQL = async (sql: string) => {
    if (order.value.needs_dba_input && !order.value.sql_ready) {
      enabled.value = false;
      return;
    }
    spin.value = !spin.value;

    const { data } = await checkSQLS({
      source_id: order.value.source_id as string,
      kind: order.value.type,
      data_base: order.value.data_base,
      sql: sql,
      work_id: order.value.work_id,
    } as SQLTestParams);
    let counter = 0;
    if (data.code!==1200 || !Array.isArray(data.payload) || !data.payload.length) {
      enabled.value=true;spin.value=false;tblRef.data=[];return;
    }
    tblRef.data = data.payload;
    tblRef.data.forEach((item: SQLTesting) => {
      if (isBlockingAuditRecord(item)) {
        counter++;
      }
    });
    enabled.value = counter !== 0;
    spin.value = !spin.value;
  };

  const testResults = useDebounceFn(() => {
    checkSQL(sqls.value);
  }, 200);

  const next = useDebounceFn(async () => {
    enabled.value = true;
    spinning.value = !spinning.value;
    const request = getNextOrderState({
      work_id: order.value.work_id as string,
      flag: order.value.current_step as number,
      tp: 'agree',
      source_id: order.value.source_id,
      sql_revision: order.value.needs_dba_input
        ? (order.value.sql_revision ?? 0)
        : undefined,
    });
    emit('close');
    await request;
    spinning.value = !spinning.value;
  }, 200);

  const undoNext = useDebounceFn(async () => {
    spinning.value = !spinning.value;
    await changeOrderStateUndo({
      work_id: order.value.work_id as string,
      tp: 'undo',
    });
    spinning.value = !spinning.value;
  }, 200);

  const executeNext = async (delay?: string) => {
    if (spinning.value || !canOperateOrder.value || queueActive.value) return;
    spinning.value = true;
    try {
      const { data } = await executeOrder(
        order.value.work_id as string,
        order.value.needs_dba_input ? (order.value.sql_revision ?? 0) : undefined,
        delay,
      );
      if (data.code !== 1200) {
        message.error(data.text);
        return;
      }
      message.success(data.text);
      emit('close');
    } finally {
      spinning.value = false;
    }
  };

  // 重试弹窗（打开即加载失败明细与剩余 SQL 预览，提交逻辑在 retryModal 内）
  const rw = ref();

  const turnRetry = () => {
    rw.value?.turnState();
  };

  // 手动标记完成弹窗（说明必填，提交逻辑在 markModal 内）
  const m = ref();

  const turnMark = () => {
    m.value?.turnState();
  };

  // DBA 特批弹窗（动作 + 必填理由），提交逻辑在 dbaModal 内
  const dba = ref();

  const turnDBA = () => {
    dba.value?.turnState();
  };

  const fetchState = async () => {
    useWebSocket(
      `${checkSchema()}${COMMON_URI}/fetch/order_state?work_id=${
        order.value.work_id
      }`,
      {
        autoReconnect: {
          retries: 3,
        },
        heartbeat: wsHeartbeat(),
        protocols: [userStore.account.token],
        onMessage: (_e, event) => {
          const status = parseInt(event.data, 10);
          if (status !== order.value.status) {
            orderStore.SET_ORDER_STATUS(status);
            loadProfile();
            revisionRef.value?.reload();
          }
        },
      },
    );
  };

  let profileVersion = 0;
  const loadProfile = async () => {
    const version = ++profileVersion;
    const sql = await fetchProfileSQL(order.value.work_id);
    if (version !== profileVersion || sql.data.code !== 1200) return;
    if (sql.data.payload.order) orderStore.ORDER_STORE(sql.data.payload.order);
    canApproveDBA.value = sql.data.payload.can_approve_dba === true;
    canOperateOrder.value = sql.data.payload.can_operate_order === true;
    orderEditor.value?.ChangeEditorText(sql.data.payload.sqls);
    sqls.value = sql.data.payload.sqls;
    commonStore.ORDER_SET_SQL(sql.data.payload.sqls);
    enabled.value = !(order.value.needs_dba_input && !order.value.sql_ready);
    tblRef.data = [];
    const { data } = await queryTimeline(
      order.value.source_id as string,
      order.value.work_id as string,
    );
    if (version !== profileVersion) return;
    if (data.code === 5555) {
      router.go(-1);
    } else {
      orderProfileArch.timeline = data.payload;
      isCurrent.value =
        orderProfileArch.timeline[order.value.current_step]?.auditor?.indexOf(
          userStore.account.user,
        ) ?? -1;
    }
  };

  onMounted(() => {
    fetchState();
    loadProfile();
  });
</script>

<style scoped>
  /* 表头文字不换行：否则「错误等级」这类中文表头会被 auto 布局压成两行 */
  :deep(.ant-table-thead th) {
    white-space: nowrap;
  }
</style>
