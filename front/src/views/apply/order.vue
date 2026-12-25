<template>
  <PageHeader class="order-heading" :title="t('order.apply.commit.title')">
    <template #extra>
      <a-button
        v-if="!direct && orderProfileArch.timeline.length"
        @click="flowOpen = true"
      >
        <template #icon><BranchesOutlined /></template
        >{{ t('order.form.flow') }}
      </a-button>
    </template>
  </PageHeader>
  <a-drawer
    v-model:open="flowOpen"
    :title="t('order.form.flow')"
    width="min(400px, 100vw)"
  >
    <a-steps direction="vertical" size="small" :current="-1">
      <a-step
        v-for="(step, index) in orderProfileArch.timeline"
        :key="index"
        :title="step.desc"
        :sub-title="checkStepState(step.type)"
      >
        <template #description
          ><p v-if="step.auditor?.length" class="people"
            >{{ t('common.relevant') }}：{{ step.auditor.join('、') }}</p
          ></template
        >
      </a-step>
    </a-steps>
  </a-drawer>
  <SQLFileDropZone
    v-slot="{ selectFile }"
    :show-picker="false"
    @file="loadSQLFile"
  >
    <div class="order-workspace">
      <section class="details" aria-labelledby="target-title">
        <h2 id="target-title">{{ t('common.apply.settings') }}</h2>
        <div class="target">
          <DatabaseOutlined aria-hidden="true" />
          <div>
            <strong :title="t('common.table.source')">{{
              orderItems.source
            }}</strong>
            <div class="muted">{{
              [orderItems.idc, currentEngine?.name].filter(Boolean).join(' · ')
            }}</div>
          </div>
        </div>
        <a-form
          layout="vertical"
          ref="formRef"
          :model="orderItems"
          :rules="rules"
          :disabled="loadingPostBtn"
        >
          <div v-if="engineError" class="feedback" role="alert"
            >{{ t('order.form.engineError')
            }}<a-button type="link" size="small" @click="fetchEngine">{{
              t('order.objects.retry')
            }}</a-button></div
          >
          <a-form-item :label="t('common.table.schema')" name="data_base">
            <a-select
              ref="databaseInput"
              :value="orderItems.data_base || undefined"
              :placeholder="t('order.form.db')"
              :loading="loadingSchemas"
              :disabled="
                loadingSchemas || !orderProfileArch.db.length || loadingPostBtn
              "
              :options="
                orderProfileArch.db.map((value) => ({ value, label: value }))
              "
              show-search
              option-filter-prop="label"
              @update:value="orderItems.data_base = $event"
              @change="onDatabaseChange"
            />
            <div
              v-if="!loadingSchemas && !orderProfileArch.db.length"
              class="feedback"
              role="alert"
            >
              {{ t(schemaError ? 'order.form.dbError' : 'order.form.dbEmpty') }}
              <a-button type="link" size="small" @click="fetchSchema">{{
                t('order.objects.retry')
              }}</a-button>
            </div>
          </a-form-item>
          <a-form-item :label="t('order.form.reason')" name="text">
            <a-textarea
              v-model:value="orderItems.text"
              ref="reasonInput"
              :auto-size="{ minRows: 3, maxRows: 7 }"
              :placeholder="t('order.form.reasonHint')"
              allow-clear
            />
          </a-form-item>
          <div v-if="currentEngine?.language === 'sql' && !testExempt && !production && !loadingTimeline" class="example">
            <a-checkbox v-model:checked="needsDBAInput">{{
              t('order.example.label')
            }}</a-checkbox>
            <p v-if="needsDBAInput" class="muted">{{
              t('order.example.tips')
            }}</p>
          </div>
          <div class="execution">
            <div v-if="timelineError" role="alert" class="feedback">
              {{ t('order.form.flowError')
              }}<a-button type="link" size="small" @click="fetchTimeline">{{
                t('order.objects.retry')
              }}</a-button>
            </div>
            <a-alert v-else-if="production" type="info" message="审批角色任一人审批通过后，由系统管理员在工单上选择立即执行或定时执行。审批有效期为 24 小时。" />
            <a-form-item
              v-else-if="!direct"
              :label="t('order.profile.exec')"
              html-for="exec-options"
            >
              <a-radio-group
                id="exec-options"
                v-model:value="execMode"
                :aria-label="t('order.profile.exec')"
                name="execMode"
                :disabled="loadingTimeline || loadingPostBtn"
              >
                <a-radio
                  value="now"
                  :disabled="needsDBAInput || loadingTimeline || loadingPostBtn"
                  >{{ t('order.exec.now') }}</a-radio
                >
                <a-radio
                  value="schedule"
                  :disabled="needsDBAInput || loadingTimeline || loadingPostBtn"
                  >{{ t('order.exec.schedule') }}</a-radio
                >
                <a-tooltip :title="t('order.exec.manual.tips')"
                  ><a-radio value="manual">{{
                    t('order.exec.manual')
                  }}</a-radio></a-tooltip
                >
              </a-radio-group>
              <template v-if="execMode === 'schedule'">
                <a-input
                  v-model:value="scheduledAt"
                  ref="timeInput"
                  class="schedule"
                  type="datetime-local"
                  :min="earliest(clock)"
                  :aria-label="t('order.form.schedule')"
                  aria-describedby="schedule-hint"
                  :status="
                    scheduledAt && invalidSchedule(clock) ? 'error' : undefined
                  "
                />
                <div id="schedule-hint" class="muted">{{
                  t('order.form.minimum')
                }}</div>
              </template>
            </a-form-item>
            <p v-else class="muted">{{ t('order.form.direct') }} 规则命中仅提醒，不影响提交和执行。</p>
            <div v-if="currentEngine?.kind === 'mysql'" class="option-row">
              <span>{{ t('order.form.backup') }}</span>
              <a-radio-group
                v-model:value="orderItems.backup"
                name="backup"
                :aria-label="t('order.form.backup')"
              >
                <a-radio :value="1">{{ t('common.yes') }}</a-radio
                ><a-radio :value="0">{{ t('common.no') }}</a-radio>
              </a-radio-group>
            </div>
            <div
              v-if="orderItems.type === 0 && supportsGhost"
              class="option-row"
            >
              <span>{{ t('order.ddl.method') }}</span>
              <a-select
                v-model:value="ddlMethod"
                :aria-label="t('order.ddl.method')"
              >
                <a-select-option value="native">{{
                  t('order.ddl.native')
                }}</a-select-option>
                <a-select-option value="gh-ost">gh-ost</a-select-option>
              </a-select>
            </div>
            <div
              v-if="orderItems.type === 1 && (dbType === 0 || dbType === 1)"
              class="option-row"
            >
              <a-tooltip :title="t('order.tx.tips')"
                ><span tabindex="0"
                  >{{ t('order.tx') }} <QuestionCircleOutlined /></span
              ></a-tooltip>
              <a-radio-group
                v-model:value="txMode"
                name="txMode"
                :aria-label="t('order.tx')"
              >
                <a-radio :value="1">{{ t('common.yes') }}</a-radio
                ><a-radio :value="0">{{ t('common.no') }}</a-radio>
              </a-radio-group>
            </div>
          </div>
        </a-form>
      </section>
      <section class="order-editor" aria-labelledby="change-title">
        <div class="order-editor-toolbar">
          <h2 id="change-title">{{ t('order.change.content') }}</h2>
          <span v-if="detected" class="change-type"
            >{{ t(`order.change.${detected.change_category}`) }} ·
            {{ detected.change_operation }}</span
          >
          <div class="file-actions">
            <ChangeTools
              :engine="currentEngine"
              :editor="editor"
              :access="String(route.query.access || '')"
              :type="detected?.type"
              compact
              @replace="orderItems.file = ''"
            />
            <a-upload
              accept=".sql,.txt"
              :show-upload-list="false"
              :before-upload="selectFile"
            >
              <a-button :title="t('common.upload.formats')"
                ><template #icon><CloudUploadOutlined /></template
                >{{ t('common.upload.label') }}</a-button
              >
            </a-upload>
          </div>
        </div>
        <p v-if="orderItems.file" class="muted file-name"
          ><FileTextOutlined /> {{ orderItems.file }}</p
        >
        <p
          v-if="
            currentEngine &&
            ['hbase', 'mongodb', 'redis'].includes(currentEngine.kind)
          "
          class="muted"
          >{{
            t(
              `order.apply.${currentEngine.kind === 'mongodb' ? 'mongo' : currentEngine.kind}.tips`,
            )
          }}</p
        >
        <a-spin :spinning="spin" :delay="100">
          <div class="editor_border">
            <Editor
              ref="editor"
              container-id="apply"
              :focus-on-mount="false"
              :review-secondary="!!detected && !blocked"
              :json-query="currentEngine?.language === 'json'"
              :redis-command="currentEngine?.language === 'redis'"
              :review-label="
                t(
                  needsDBAInput
                    ? 'order.change.classify'
                    : 'order.change.review',
                )
              "
              @get-values="!loadingPostBtn && testResults()"
              @change-content="invalidateReview"
            >
              <template #actions>
                <a-button
                  v-if="currentEngine?.explain"
                  :disabled="!orderItems.data_base || !hasContent"
                  @click="planRef?.show(editor.GetValue())"
                  >{{ t('order.objects.plan') }}</a-button
                >
                <span class="shortcut muted"
                  >{{ shortcut }} + E · {{ t('order.form.all') }}</span
                >
              </template>
            </Editor>
          </div>
          <SplitPreview
            v-if="split.length"
            :parts="split"
            @cancel="split = []"
            @confirm="confirmSplit"
          />
          <RiskSummary v-if="detected?.risk_level" :review="detected" />
          <a-alert
            v-if="needsDBAInput && detected"
            type="info"
            show-icon
            :message="t('order.change.example')"
          />
          <AuditResults v-else :records="records" />
        </a-spin>
        <ExecutionPlan
          ref="planRef"
          :source-id="orderItems.source_id"
          :database="orderItems.data_base"
        />
        <ObjectInspector
          v-model="orderItems.table"
          start-collapsed
          :source-id="orderItems.source_id"
          :database="orderItems.data_base"
          :engine="currentEngine"
        />
        <p v-if="currentEngine" class="muted recovery"
          ><InfoCircleOutlined />{{ t('order.form.recovery') }}：{{
            recoveryAdvice(currentEngine.db_type, detected?.type)
          }}</p
        >
      </section>
      <footer class="order-settings">
        <div
          class="next-step"
          role="status"
          :class="{ problem: reviewFailed || blocked || postFailed }"
        >
          <LoadingOutlined
            v-if="loadingPostBtn || spin || loadingTimeline || loadingSchemas"
          />
          <ExclamationCircleOutlined
            v-else-if="reviewFailed || blocked || postFailed"
          />
          <CheckCircleOutlined
            v-else-if="submitted || (canSubmit && detected)"
            class="ok"
          />
          <InfoCircleOutlined v-else />
          <a-button
            v-if="missingInput"
            type="link"
            size="small"
            @click="missingInput.focus()"
            >{{ statusText }}</a-button
          >
          <span v-else>{{ statusText }}</span>
        </div>
        <a-button
          type="primary"
          :loading="loadingPostBtn"
          :disabled="!canSubmit"
          @click="postOrder"
          >{{ t(direct ? 'order.exec.submit' : 'order.form.submit') }}</a-button
        >
      </footer>
    </div>
  </SQLFileDropZone>
</template>

<script lang="ts" setup>
  import RiskSummary from '@/components/orderProfile/riskSummary.vue';
  import ChangeTools from './ChangeTools.vue';
  import SplitPreview from './SplitPreview.vue';
  import {
    hasPlaceholders,
    recoveryAdvice,
    setSplitDraft,
  } from '@/lib/changeTools';
  import type { SplitPart } from '@/apis/orderPostApis';
  import Editor from '@/components/editor/editor.vue';
  import { getEngines, type EngineDescriptor } from '@/apis/engines';
  import AuditResults from '@/components/objectInspector/auditResults.vue';
  import ObjectInspector from '@/components/objectInspector/objectInspector.vue';
  import ExecutionPlan from '@/components/objectInspector/executionPlan.vue';
  import {
    BranchesOutlined,
    DatabaseOutlined,
    QuestionCircleOutlined,
    CheckCircleOutlined,
    FileTextOutlined,
    LoadingOutlined,
    ExclamationCircleOutlined,
    InfoCircleOutlined,
    CloudUploadOutlined,
  } from '@ant-design/icons-vue';
  import SQLFileDropZone from '@/components/sqlFileDropZone/sqlFileDropZone.vue';
  import JunoMixin from '@/mixins/juno';
  import { computed, onMounted, ref, onUnmounted, watch } from 'vue';
  import { useNow, useIntervalFn } from '@vueuse/core';
  import { useRoute, onBeforeRouteLeave } from 'vue-router';
  import { SQLTesting } from '@/types';
  import { isBlockingAuditRecord } from '@/lib/audit';
  import FetchMixins from '@/mixins/fetch';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { querySchemaList, queryTimeline } from '@/apis/source';
  import dayjs from 'dayjs';
  import { App } from 'ant-design-vue';
  const { message, modal } = App.useApp();
  import {
    reviewChange,
    type DetectedChange,
    userPostOrder,
  } from '@/apis/orderPostApis';
  import CommonMixins from '@/mixins/common';
  import { mongoCollection, readSQLFile } from '@/lib';
  import router from '@/router';
  import { useCommonStore } from '@/store';
  import { useI18n } from 'vue-i18n';
  import { useSqlCompletion } from '@/components/editor/impl';

  const { t } = useI18n();

  const shortcut = /Mac/.test(navigator.platform) ? 'Cmd' : 'Ctrl';
  const flowOpen = ref(false);
  const loadingSchemas = ref(true);
  const loadingTimeline = ref(true);
  const schemaError = ref(false);
  const production = ref(false);
  const timelineError = ref(false);
  const hasContent = ref(false);
  const reviewFailed = ref(false);
  const outdated = ref(false);
  const submitted = ref(false);
  const postFailed = ref(false);
  type Focusable = { focus: () => void };
  const databaseInput = ref<Focusable>();
  const reasonInput = ref<Focusable>();
  const timeInput = ref<Focusable>();

  const currentEngine = ref<EngineDescriptor>();
  const planRef = ref<InstanceType<typeof ExecutionPlan>>();

  const loadingPostBtn = ref(false);

  const spin = ref(false);
  const auditVersion = ref(0);
  const detected = ref<DetectedChange>();

  const formRef = ref();

  const route = useRoute();

  const commonStore = useCommonStore();

  const engineError = ref(false);

  const { checkStepState } = CommonMixins();

  const rules = {
    data_base: [
      {
        required: true,
        message: t('order.change.database'),
        trigger: 'change',
      },
    ],
    text: [
      {
        required: true,
        whitespace: true,
        message: t('order.form.needReason'),
        trigger: 'blur',
      },
    ],
  };

  const { orderItems } = JunoMixin();
  const records = ref<SQLTesting[]>([]);
  const { orderProfileArch, editor } = FetchMixins();

  const dbType = ref(0);

  const {
    nonFields,
    register: registerCompletion,
    dispose: disposeCompletion,
  } = useSqlCompletion();

  // 接口精确至分钟。按完整日期算最早时间，跨小时、跨日也保留十分钟间隔。
  const scheduledAt = ref('');
  const clock = useNow({ scheduler: (tick) => useIntervalFn(tick, 10000) });
  const earliest = (now: Date) =>
    dayjs(Math.ceil(now.getTime() / 60000) * 60000)
      .add(10, 'minute')
      .format('YYYY-MM-DDTHH:mm');

  // delay 对应立即执行 none、定时 YYYY-MM-DD HH:mm 或人工 manual。
  const execMode = ref('now');
  const testExempt = ref(false);

  // 工单级事务模式（默认关闭）：仅 DML + SQL 类数据源显示，提交时随工单落库
  const txMode = ref(0);
  const ddlMethod = ref<'native' | 'gh-ost'>('native');
  const supportsGhost = ref(false);
  const needsDBAInput = ref(false);
  const direct = computed(
    () =>
      !needsDBAInput.value && (detected.value?.test_exempt ?? testExempt.value),
  );
  const split = ref<SplitPart[]>([]);
  const scheduling = computed(
    () => !direct.value && execMode.value === 'schedule',
  );
  const invalidSchedule = (now: Date) =>
    scheduling.value &&
    (!scheduledAt.value || scheduledAt.value < earliest(now));
  const blocked = computed(
    () => !!detected.value && records.value.some(isBlockingAuditRecord),
  );
  const missing = computed(() => {
    if (!orderItems.data_base)
      return { label: 'order.change.database', input: databaseInput.value };
    if (!orderItems.text.trim())
      return { label: 'order.form.needReason', input: reasonInput.value };
    if (invalidSchedule(clock.value))
      return {
        label: scheduledAt.value ? 'order.form.minimum' : 'order.form.schedule',
        input: timeInput.value,
      };
    if (!hasContent.value)
      return { label: 'order.change.empty', input: editor.value };
    return undefined;
  });
  const canSubmit = computed(
    () =>
      !!currentEngine.value &&
      !loadingSchemas.value &&
      !loadingTimeline.value &&
      !timelineError.value &&
      !loadingPostBtn.value &&
      !spin.value &&
      !submitted.value &&
      !missing.value &&
      (detected.value ? !blocked.value : direct.value),
  );
  const statusKey = computed(() => {
    if (spin.value) return 'order.form.checking';
    if (loadingPostBtn.value) return 'order.form.sending';
    if (submitted.value) return 'order.form.success';
    if (engineError.value) return 'order.form.engineError';
    if (!currentEngine.value || loadingSchemas.value || loadingTimeline.value)
      return 'order.form.loading';
    if (timelineError.value) return 'order.form.flowError';
    if (schemaError.value) return 'order.form.dbError';
    if (!orderProfileArch.db.length) return 'order.form.dbEmpty';
    if (!orderItems.data_base) return 'order.change.database';
    if (postFailed.value) return 'order.form.postError';
    if (split.value.length) return 'order.form.split';
    if (reviewFailed.value) return 'order.form.reviewError';
    if (blocked.value) return 'order.form.blocked';
    if (missing.value) return missing.value.label;
    if (!detected.value) {
      if (direct.value) return 'order.form.direct';
      if (outdated.value) return 'order.form.recheck';
      return needsDBAInput.value ? 'order.form.classify' : 'order.form.review';
    }
    if (needsDBAInput.value) return 'order.change.example';
    return 'order.form.ready';
  });
  const statusText = computed(() =>
    t(statusKey.value, { database: orderItems.data_base }),
  );
  const missingInput = computed(() =>
    missing.value?.label === statusKey.value ? missing.value.input : undefined,
  );
  let transferring = false;
  const confirmSplit = async () => {
    if (
      !split.value.length ||
      transferring ||
      direct.value ||
      needsDBAInput.value
    )
      return;
    transferring = true;
    setSplitDraft({
      source: orderItems.source_id,
      database: orderItems.data_base,
      text: orderItems.text,
      backup: orderItems.backup,
      parts: split.value,
    });
    try {
      if (await router.push('/apply/batch')) setSplitDraft();
    } catch (e) {
      setSplitDraft();
      throw e;
    } finally {
      transferring = false;
    }
  };
  const invalidateReview = () => {
    hasContent.value = !!editor.value?.GetValue().trim();
    outdated.value ||= !!detected.value || spin.value;
    submitted.value = false;
    reviewFailed.value = false;
    postFailed.value = false;
    auditVersion.value++;
    detected.value = undefined;
    split.value = [];
    orderItems.type = -1;
    txMode.value = 0;
    ddlMethod.value = 'native';
    spin.value = false;
    records.value = [];
    planRef.value?.clear();
  };
  watch(needsDBAInput, (value) => {
    if (value) execMode.value = 'manual';
    void fetchTimeline();
    invalidateReview();
  });

  watch(execMode, () => {
    scheduledAt.value = '';
  });
  const onDatabaseChange = () => {
    invalidateReview();
    if (currentEngine.value?.language === 'sql') fetchFields();
  };

  // Always check exactly the document that postOrder will send, never a selection.
  const testResults = async () => {
    if (spin.value) return;
    const source = orderItems.source_id;
    const database = orderItems.data_base;
    const content = editor.value.GetValue();
    if (!database) {
      databaseInput.value?.focus();
      return message.warning(t('order.change.database'));
    }
    if (!content.trim() || hasPlaceholders(content)) {
      editor.value.focus?.();
      return message.warning(
        t(content.trim() ? 'order.form.template' : 'order.change.empty'),
      );
    }
    reviewFailed.value = false;
    postFailed.value = false;
    submitted.value = false;
    outdated.value = false;
    const version = ++auditVersion.value;
    spin.value = true;
    detected.value = undefined;
    split.value = [];
    records.value = [];
    try {
      const { data } = await reviewChange({
        source_id: source,
        data_base: database,
        sql: content,
        needs_dba_input: needsDBAInput.value,
      });
      if (
        version !== auditVersion.value ||
        source !== orderItems.source_id ||
        database !== orderItems.data_base ||
        content !== editor.value.GetValue()
      )
        return;
      if (
        data.code === 1200 &&
        data.payload?.split?.length &&
        !direct.value &&
        !needsDBAInput.value
      ) {
        split.value = data.payload.split;
        return;
      }
      if (data.code !== 1200 || !data.payload?.change) return;
      const { change, records: rows } = data.payload;
      if (change.type !== 0 && change.type !== 1) return;
      if (!Array.isArray(rows) || (!needsDBAInput.value && !rows.length))
        return;
      orderItems.type = change.type;
      detected.value = change;
      if (!needsDBAInput.value) testExempt.value = !!change.test_exempt;
      records.value = rows;
      return version;
    } catch {
      // 过期检测不覆盖新内容，失败时在下方显示重试提示。
      return;
    } finally {
      if (version === auditVersion.value) {
        reviewFailed.value = !detected.value && !split.value.length;
        spin.value = false;
      }
    }
  };

  // 只提取简单键名用于展示，不解析带空格的引号键。
  const redisKey = (text: string): string => {
    const m = text.trim().match(/^\S+\s+(\S+)/);
    return m ? m[1].replace(/^["']|["']$/g, '') : '';
  };

  const postOrder = () => {
    if (!canSubmit.value) return;
    if (invalidSchedule(new Date()))
      return message.warning(t('order.form.minimum'));
    postFailed.value = false;
    const version = auditVersion.value;
    const immediate = direct.value;
    loadingPostBtn.value = true;
    formRef.value
      .validate()
      .then(async () => {
        if (version !== auditVersion.value || immediate !== direct.value)
          return;
        if (immediate && !detected.value) {
          const reviewed = await testResults();
          if (reviewed !== auditVersion.value || !direct.value) return;
        }
        if (blocked.value || spin.value || !detected.value) return;
        if (
          !orderItems.text.trim() ||
          invalidSchedule(new Date()) ||
          loadingTimeline.value ||
          timelineError.value
        )
          return;
        const wrapper = Object.assign({}, orderItems);
        wrapper.delay = scheduling.value
          ? scheduledAt.value.replace('T', ' ')
          : execMode.value === 'manual'
            ? 'manual'
            : 'none';
        wrapper.sql = editor.value.GetValue();
        if (!wrapper.sql?.trim()) {
          message.error(t('order.example.sql.required'));
          return;
        }
        wrapper.needs_dba_input =
          currentEngine.value?.language === 'sql' && needsDBAInput.value;
        if (wrapper.needs_dba_input) wrapper.delay = 'manual';
        else if (immediate) wrapper.delay = 'none';
        wrapper.tx_mode =
          wrapper.type === 1 && (dbType.value === 0 || dbType.value === 1)
            ? txMode.value
            : 0;
        if (currentEngine.value?.kind !== 'mysql') wrapper.backup = 0;
        wrapper.ddl_method =
          wrapper.type === 0 && supportsGhost.value
            ? ddlMethod.value
            : 'native';
        // 命令式数据源用集合名或键名标识工单目标。
        if (dbType.value === 2 && !wrapper.table) {
          wrapper.table = mongoCollection(wrapper.sql || '');
        } else if (dbType.value === 3 && !wrapper.table) {
          wrapper.table = redisKey(wrapper.sql || '');
        }
        orderProfileArch.timeline.forEach((item) => {
          wrapper.relevant = wrapper.relevant.concat(item.auditor || []);
        });
        const submittedVersion = auditVersion.value;
        const { data } = await userPostOrder(wrapper);
        if (submittedVersion !== auditVersion.value) return;
        if (data.code === 1200) {
          submitted.value = true;
        } else postFailed.value = true;
      })
      .catch((error: { errorFields?: unknown }) => {
        if (!error?.errorFields) postFailed.value = true;
      })
      .finally(() => (loadingPostBtn.value = false));
  };

  // 浏览器本地读取文件，工单保留文件名供追溯。
  const loadSQLFile = async (file: File) => {
    const version = auditVersion.value;
    const replace = async () => {
      try {
        const sql = await readSQLFile(file);
        if (version !== auditVersion.value || loadingPostBtn.value)
          return message.warning(t('order.form.changed'));
        editor.value.ChangeEditorText(sql);
        orderItems.file = file.name;
        if (orderItems.data_base) await testResults();
      } catch (e) {
        message.error((e as Error).message);
      }
    };
    if (hasContent.value)
      modal.confirm({
        title: t('order.form.replace'),
        content: t('order.form.replaceHint', { name: file.name }),
        onOk: replace,
      });
    else await replace();
  };
  const fetchFields = async () => {
    await registerCompletion(
      orderItems.source_id,
      orderItems.data_base,
      true,
      nonFields.value,
    );
  };

  const fetchHighLight = async () => {
    await registerCompletion(
      orderItems.source_id,
      orderItems.source_id,
      false,
      [],
    );
  };

  const fetchSchema = async () => {
    loadingSchemas.value = true;
    schemaError.value = false;
    try {
      const { data } = await querySchemaList(orderItems.source_id, true);
      if (data.code !== 1200 || !Array.isArray(data.payload)) {
        schemaError.value = true;
        return;
      }
      orderProfileArch.db = data.payload;
    } catch {
      schemaError.value = true;
    } finally {
      loadingSchemas.value = false;
    }
  };

  let flowVersion = 0;
  const fetchTimeline = async () => {
    const version = ++flowVersion;
    loadingTimeline.value = true;
    timelineError.value = false;
    production.value = false;
    orderProfileArch.timeline = [];
    const example = needsDBAInput.value;
    try {
      const { data } = await queryTimeline(orderItems.source_id, '', example);
      if (version !== flowVersion) return;
      if (data.code === 5555) {
        message.error(data.text);
        router.replace('/apply/list');
      }
      if (data.code !== 1200 || !Array.isArray(data.payload)) {
        timelineError.value = true;
        return;
      }
      orderProfileArch.timeline = data.payload;
      production.value = data.payload[0]?.production === true;
      if (production.value) {
        needsDBAInput.value = false;
        execMode.value = 'manual';
      }
      testExempt.value = !data.payload.length;
      if (testExempt.value) needsDBAInput.value = false;
      if (testExempt.value) execMode.value = 'now';
    } catch {
      if (version === flowVersion) timelineError.value = true;
    } finally {
      if (version === flowVersion) loadingTimeline.value = false;
    }
  };
  const fetchEngine = async () => {
    engineError.value = false;
    try {
      const { data } = await getEngines();
      currentEngine.value = data.payload.find(
        (engine) => engine.db_type === dbType.value,
      );
      if (!currentEngine.value) {
        engineError.value = true;
        return;
      }
      supportsGhost.value = !!currentEngine.value.online_schema_change;
      if (currentEngine.value.language === 'sql') void fetchHighLight();
    } catch {
      engineError.value = true;
    }
  };
  onMounted(() => {
    orderItems.type = -1;
    orderItems.idc = route.query.idc as string;
    orderItems.source = route.query.source as string;
    orderItems.source_id = route.query.source_id as string;
    dbType.value = parseInt(route.query.db_type as string) || 0;

    fetchEngine();
    fetchSchema();
    fetchTimeline();

    route.query.remark === 'true'
      ? editor.value.ChangeEditorText(commonStore.sql)
      : null;

    window.onbeforeunload = function () {
      if (
        !submitted.value &&
        (editor.value.GetValue() || orderItems.text.trim())
      ) {
        return t('common.leave');
      }
    };
  });

  onBeforeRouteLeave((to) => {
    if (transferring && to.path === '/apply/batch') return true;
    if (
      submitted.value ||
      (!editor.value?.GetValue() && !orderItems.text.trim())
    )
      return true;
    return new Promise<boolean>((resolve) => {
      modal.warning({
        content: t('common.leave'),
        okCancel: true,
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      });
    });
  });

  onUnmounted(() => {
    auditVersion.value++;
    flowVersion++;
    window.onbeforeunload = null;
    disposeCompletion();
  });
</script>

<style scoped>
  .order-workspace {
    display: grid;
    grid-template-columns: clamp(330px, 30%, 390px) minmax(0, 1fr);
    background: var(--ui-surface);
    color: var(--ui-text);
    border: 1px solid var(--ui-border);
    border-radius: 12px;
    container-type: inline-size;
  }
  .details,
  .order-editor {
    min-width: 0;
    padding: 20px;
  }
  .details {
    border-inline-end: 1px solid var(--ui-border);
  }
  h2 {
    margin: 0;
    font-size: 16px;
    line-height: 36px;
    font-weight: 600;
    color: var(--ui-text);
  }
  .target,
  .order-editor-toolbar,
  .option-row,
  .order-settings,
  .next-step,
  .file-actions,
  .recovery {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .target {
    margin: 12px 0 16px;
    overflow-wrap: anywhere;
  }
  .target .anticon {
    font-size: 20px;
    color: var(--ui-text-muted);
  }
  .target strong {
    font-size: 15px;
    font-weight: 600;
  }
  .muted,
  .change-type,
  .feedback {
    font-size: 13px;
    line-height: 1.6;
    color: var(--ui-text-muted);
  }
  .example p,
  .execution p {
    margin: 6px 0 0;
  }
  .details :deep(.ant-form-item) {
    margin-bottom: 16px;
  }
  .details :deep(.ant-form-item-label) {
    padding-bottom: 6px;
  }
  .details :deep(.ant-form-item-label > label) {
    font-weight: 500;
  }
  .details :deep(.ant-select-selection-placeholder),
  .details :deep(textarea::placeholder),
  .order-editor :deep(.ant-select-selection-placeholder) {
    color: var(--ui-text-muted);
  }
  .details :deep(.ant-radio-group) {
    display: flex;
    gap: 6px 14px;
    flex-wrap: wrap;
  }
  .details :deep(.ant-radio-wrapper) {
    margin: 0;
  }
  .details :deep(.ant-radio-wrapper > span:last-child) {
    padding-inline: 6px 0;
  }
  .execution {
    margin-top: 18px;
    border-top: 1px solid var(--ui-border);
    padding-top: 16px;
  }
  .execution .schedule {
    margin: 10px 0 4px;
    width: 100%;
  }
  .option-row {
    justify-content: space-between;
    flex-wrap: wrap;
    min-height: 32px;
    margin-top: 8px;
  }
  .option-row .ant-select {
    min-width: 128px;
  }
  .order-editor-toolbar {
    flex-wrap: wrap;
    margin-bottom: 16px;
  }
  .file-actions {
    margin-inline-start: auto;
    flex-wrap: wrap;
    gap: 8px;
  }
  .file-name,
  .people,
  .next-step {
    overflow-wrap: anywhere;
  }
  .shortcut {
    align-self: center;
    margin-inline-start: auto;
  }
  .recovery {
    margin: 12px 0 0;
    align-items: flex-start;
    gap: 6px;
  }
  .recovery .anticon {
    margin-top: 4px;
  }
  .order-settings {
    grid-column: 1/-1;
    justify-content: space-between;
    gap: 16px;
    border-top: 1px solid var(--ui-border);
    padding: 16px 20px;
    background: var(--ui-surface-2);
    border-radius: 0 0 12px 12px;
  }
  .order-settings > .ant-btn {
    min-width: 132px;
  }
  .next-step {
    color: var(--ui-text-muted);
    min-width: 0;
    gap: 8px;
  }
  .next-step .ant-btn-link {
    padding-inline: 0;
    white-space: normal;
    text-align: start;
    height: auto;
  }
  .next-step .anticon {
    font-size: 16px;
  }
  .ok {
    color: var(--ui-chart-secondary);
  }
  .problem {
    color: #b42318;
  }
  :global([data-theme='dark'] .order-settings .problem) {
    color: #ffa6a0;
  }
  @container (max-width: 1000px) {
    .shortcut {
      display: none;
    }
  }
  @media (min-width: 992px) and (min-height: 560px) {
    .order-settings {
      position: sticky;
      bottom: 0;
      z-index: 5;
      padding-inline-end: 64px;
    }
    .order-workspace :deep(:focus) {
      scroll-margin-bottom: 88px;
    }
  }
  @media (max-width: 991px) {
    .order-workspace {
      grid-template-columns: minmax(0, 1fr);
    }
    .details {
      border-inline-end: none;
      border-bottom: 1px solid var(--ui-border);
    }
  }
  @media (max-width: 767px) {
    .order-heading :deep(.page-header-main) {
      flex-basis: auto;
    }
    .order-heading {
      gap: 8px;
      margin-bottom: 14px;
    }
    .order-heading .ant-btn {
      min-height: 40px;
    }
    .order-heading :deep(.page-header-main) {
      min-width: 126px;
    }
    .details,
    .order-editor,
    .order-settings {
      padding: 16px;
    }
    .target {
      margin-top: 8px;
    }
    .order-settings {
      flex-direction: column;
      align-items: stretch;
      gap: 12px;
    }
    .order-workspace :deep(.ant-btn:not(.ant-btn-sm)) {
      min-height: 40px;
    }
    .order-workspace :deep(.ant-radio-wrapper) {
      min-height: 36px;
      align-items: center;
    }
    .order-workspace :deep(.ant-radio) {
      align-self: center;
      top: 0;
    }
    .order-editor :deep(.editor-actions) {
      padding: 10px;
    }
    .order-editor :deep(.editor-actions .ant-btn) {
      padding-inline: 9px;
    }
    .order-editor-toolbar {
      gap: 8px;
    }
    .file-actions {
      margin-inline-start: 0;
      width: 100%;
    }
    .file-actions :deep(.ant-btn) {
      padding-inline: 10px;
    }
  }
</style>
