<template>
  <PageHeader title="项目工单 · 联合变更"></PageHeader>
  <a-row :gutter="24" type="flex" justify="center">
    <a-col :span="24">
      <a-card v-if="sourceOptions.length">
        <a-alert type="info" show-icon message="生产项目逐条审批。全部通过后，由系统管理员在批次进度中选择立即执行或定时执行。" />
        <a-form layout="vertical">
          <a-row :gutter="16">
            <a-col :xs="24" :sm="12" :xl="6">
              <a-form-item label="变更类型">
                <span v-if="mixed">联合变更</span>
                <span v-else-if="blocks[0]?.change">{{
                  $t(`order.change.${blocks[0].change.change_category}`)
                }}</span>
                <span v-else>{{ $t('order.change.pending') }}</span>
              </a-form-item>
            </a-col>
            <a-col v-if="hasMySQL" :xs="24" :sm="12" :xl="6">
              <a-form-item label="MySQL 备份">
                <a-radio-group v-model:value="backup">
                  <a-radio :value="1">是</a-radio>
                  <a-radio :value="0">否</a-radio>
                </a-radio-group>
              </a-form-item>
            </a-col>

            <a-col v-if="canUseTransaction" :xs="24" :sm="12" :xl="6">
              <a-form-item label="MySQL / PostgreSQL 单条 DML 工单事务">
                <a-tooltip :title="$t('order.tx.tips')" placement="right">
                  <a-radio-group v-model:value="txMode">
                    <a-radio :value="1">是</a-radio>
                    <a-radio :value="0">否</a-radio>
                  </a-radio-group>
                </a-tooltip>
              </a-form-item>
            </a-col>
            <a-col :xs="24" :sm="24" :xl="12">
              <a-form-item label="执行方式"
                >按明细顺序串行执行，失败即停；已完成的变更不会跨库回滚。</a-form-item
              >
            </a-col>
            <a-col :span="24">
              <a-form-item label="工单说明">
                <a-textarea
                  v-model:value="text"
                  :rows="2"
                  placeholder="如：v2.3.0 版本迭代"
                  show-count
                  allow-clear
                ></a-textarea>
              </a-form-item>
            </a-col>
          </a-row>
        </a-form>
      </a-card>

      <a-card
        v-for="(b, i) in blocks"
        :key="b.uid"
        size="small"
        style="margin-top: 16px"
      >
        <template #title>
          <span>明细 {{ i + 1 }}</span>
          <a-tag v-if="blockEngine(b)" style="margin-left: 8px">{{
            blockEngine(b)?.name
          }}</a-tag>
          <small>{{ i ? `依赖明细 ${i}` : '首先执行' }}</small>
          <a-tag v-if="b.change" color="blue" style="margin-left: 8px"
            >{{ $t(`order.change.${b.change.change_category}`) }} ·
            {{ b.change.change_operation }}</a-tag
          >
        </template>
        <template #extra>
          <a-button v-if="i > 0" type="text" @click="moveBlock(i, -1)"
            >上移</a-button
          >
          <a-button
            v-if="i + 1 < blocks.length"
            type="text"
            @click="moveBlock(i, 1)"
            >下移</a-button
          >
          <a-button
            v-if="blocks.length > 1"
            type="text"
            danger
            @click="removeBlock(i)"
            >删除</a-button
          >
        </template>
        <SQLFileDropZone @file="(file) => loadBlockFile(file, b.uid)">
          <a-row :gutter="16">
            <a-col :xs="24" :xl="5" class="block-side">
              <a-form layout="vertical">
                <a-form-item
                  :label="$t('common.table.source')"
                  :required="true"
                >
                  <a-select
                    v-model:value="b.source_id"
                    class="block-select"
                    show-search
                    :options="sourceOptions"
                    option-filter-prop="label"
                    placeholder="选择数据源"
                    @change="() => onSourceChange(b)"
                  ></a-select>
                </a-form-item>
                <a-form-item
                  :label="$t('common.table.schema')"
                  :required="true"
                >
                  <a-select
                    v-model:value="b.data_base"
                    class="block-select"
                    show-search
                    placeholder="选择目标库"
                    @change="() => recheckBlock(b)"
                  >
                    <a-select-option v-for="d in b.dbList" :key="d">{{
                      d
                    }}</a-select-option>
                  </a-select>
                </a-form-item>
                <a-form-item
                  v-if="supportsGhost(b)"
                  :label="$t('order.ddl.method')"
                >
                  <a-select v-model:value="b.ddl_method" class="block-select">
                    <a-select-option value="native">{{
                      $t('order.ddl.native')
                    }}</a-select-option>
                    <a-select-option value="gh-ost">gh-ost</a-select-option>
                  </a-select>
                </a-form-item>
                <a-form-item v-if="blockEngine(b)?.language === 'sql'">
                  <a-checkbox
                    v-model:checked="b.needs_dba_input"
                    @change="() => recheckBlock(b)"
                    >{{ $t('order.example.label') }}</a-checkbox
                  >
                  <a-typography-paragraph
                    v-if="b.needs_dba_input"
                    type="secondary"
                  >
                    {{ $t('order.example.tips') }}
                  </a-typography-paragraph>
                </a-form-item>
              </a-form>
              <a-space wrap class="block-upload">
                <span
                  v-if="b.file"
                  style="color: #888; word-break: break-all"
                  >{{ b.file }}</span
                >
              </a-space>
            </a-col>
            <a-col :xs="24" :xl="19">
              <p
                v-if="blockEngine(b)?.kind === 'hbase'"
                class="input-format-hint"
                >{{ $t('order.apply.hbase.tips') }}</p
              >
              <p v-if="isMongoBlock(b)" class="input-format-hint">{{
                $t('order.apply.mongo.tips')
              }}</p>
              <p
                v-if="blockEngine(b)?.kind === 'redis'"
                class="input-format-hint"
                >{{ $t('order.apply.redis.tips') }}</p
              >
              <ChangeTools
                :engine="blockEngine(b)"
                :editor="editorRefs[b.uid]"
                :type="b.change?.type"
                :access="accessMap[b.source_id]"
              />
              <SplitPreview
                v-if="b.split?.length"
                :parts="b.split"
                @cancel="b.split = undefined"
                @confirm="expandBlock(b, b.split)"
              />
              <Editor
                :ref="(el) => setEditorRef(el, b.uid)"
                :container-id="`batch-editor-${b.uid}`"
                :json-query="blockEngine(b)?.language === 'json'"
                :redis-command="blockEngine(b)?.language === 'redis'"
                :review-label="
                  $t(
                    b.needs_dba_input
                      ? 'order.change.classify'
                      : 'order.change.review',
                  )
                "
                @get-values="
                  checkBlock(b.uid, editorRefs[b.uid]?.GetValue() || '')
                "
                @change-content="invalidateBlock(b)"
              >
                <template #actions>
                  <a-button
                    v-if="blockEngine(b)?.explain"
                    :disabled="!b.data_base"
                    @click="
                      planRefs[b.uid]?.show(editorRefs[b.uid]?.GetValue() || '')
                    "
                    >{{ $t('order.objects.plan') }}</a-button
                  >
                </template>
              </Editor>
              <RiskSummary v-if="b.change?.risk_level" :review="b.change" />
              <AuditResults :records="b.auditRecords" />
              <ExecutionPlan
                :ref="(el) => setPlanRef(el, b.uid)"
                :source-id="b.source_id"
                :database="b.data_base"
              />
              <ObjectInspector
                v-model="b.table"
                :source-id="b.source_id"
                :database="b.data_base"
                :engine="blockEngine(b)"
              />
              <a-alert
                v-if="b.errCount > 0 && !b.needs_dba_input"
                type="error"
                :message="`存在 ${b.errCount} 条错误级规则未通过，请修正后再提交`"
                style="margin-top: 8px"
              />
            </a-col>
          </a-row>
        </SQLFileDropZone>
      </a-card>

      <div v-if="sourceOptions.length" class="batch-actions">
        <a-button :disabled="blocks.length >= 50" @click="addBlock"
          >+ 添加明细</a-button
        >
        <span
          >{{ blocks.filter((b) => b.change && !b.errCount).length }} /
          {{ blocks.length }} 条已通过检测</span
        >
        <a-button
          :loading="checking"
          :disabled="posting || alreadySubmitted"
          @click="checkAll"
          >检测全部</a-button
        >
        <a-button
          type="primary"
          :loading="posting"
          :disabled="
            checking ||
            posting ||
            alreadySubmitted ||
            blocks.some((b) => b.split?.length) ||
            blocks.some((b) => b.errCount > 0)
          "
          @click="postBatch"
          >提交项目工单</a-button
        >
      </div>

      <a-card title="批次进度 / 批量执行" style="margin-top: 16px">
        <div class="batch-lookup">
          <a-input
            v-model:value="batchId"
            placeholder="输入批次号查询进度"
            aria-label="批次号"
            @press-enter="loadBatch()"
            allow-clear
          />
          <a-button :loading="loadingBatch" @click="loadBatch()">查询</a-button>
          <OperationsExecution
            v-if="batchDeadline"
            :key="loadedId"
            :target="`批次 ${loadedId}`"
            :until="batchDeadline"
            :busy="executing"
            batch
            @execute="doExecute"
          />
          <a-popconfirm
            v-else-if="!productionBatch || batchReady"
            title="按提交顺序串行执行批次内所有等待执行的子工单，任一失败即停止，确认执行？"
            @confirm="doExecute()"
          >
            <a-button
              type="primary"
              danger
              :loading="executing"
              :disabled="!batchReady"
              >批量执行</a-button
            >
          </a-popconfirm>
        </div>

        <c-table
          :scroll="{ x: 880 }"
          v-if="batchRef.data.length"
          :tbl-ref="batchRef"
          style="margin-top: 16px"
          row-key="work_id"
        >
          <template #bodyCell="{ column, record }">
            <RiskSummary
              v-if="column.key === 'risk_level'"
              :review="record"
              compact
            />
            <template v-if="column.key === 'dependency'">{{
              record.dependency || '—'
            }}</template>
            <template v-if="column.key === 'status'">
              <a-tag :color="statusMap[record.status]?.color">{{
                record.needs_dba_input &&
                !record.sql_ready &&
                record.status === 5
                  ? $t('order.example.waiting')
                  : (statusMap[record.status]?.txt ?? record.status)
              }}</a-tag
              ><div v-if="record.queue_actor">执行人：{{ record.queue_actor }}</div>
              <div v-if="record.blocked">等待 {{ record.blocked }} 成功</div
              ><div v-else-if="record.queue_reason">{{
                record.queue_reason
              }}</div>
            </template>
          </template>
        </c-table>

        <a-list
          v-if="execResults.length"
          size="small"
          style="margin-top: 16px"
          :data-source="execResults"
          row-key="work_id"
        >
          <template #renderItem="{ item }">
            <a-list-item>
              <a-space wrap>
                <a-tag :color="item.ok ? 'green' : 'red'">{{
                  item.ok ? '已受理' : '失败'
                }}</a-tag>
                <span>{{ item.source }} / {{ item.data_base }}</span>
                <span style="color: #999">{{ item.work_id }}</span>
                <span v-if="item.msg">{{ item.msg }}</span>
              </a-space>
            </a-list-item>
          </template>
        </a-list>
      </a-card>
    </a-col>
  </a-row>
</template>

<script lang="ts" setup>
  import RiskSummary from '@/components/orderProfile/riskSummary.vue';
  import { computed, onMounted, reactive, ref, nextTick } from 'vue';
  import { tableRef } from '@/components/table';
  import { App } from 'ant-design-vue';
  const { message } = App.useApp();

  import OperationsExecution from '@/components/orderProfile/OperationsExecution.vue';
  import ChangeTools from './ChangeTools.vue';
  import SplitPreview from './SplitPreview.vue';
  import { hasPlaceholders, takeSplitDraft } from '@/lib/changeTools';
  import type { SplitPart } from '@/apis/orderPostApis';
  import Editor from '@/components/editor/editor.vue';
  import AuditResults from '@/components/objectInspector/auditResults.vue';
  import ObjectInspector from '@/components/objectInspector/objectInspector.vue';
  import ExecutionPlan from '@/components/objectInspector/executionPlan.vue';
  import SQLFileDropZone from '@/components/sqlFileDropZone/sqlFileDropZone.vue';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { querySourceList, querySchemaList } from '@/apis/source';
  import { mongoCollection, readSQLFile } from '@/lib';
  import { getEngines, type EngineDescriptor } from '@/apis/engines';
  import { isBlockingAuditRecord } from '@/lib/audit';
  import {
    userPostBatchOrder,
    getBatchOrders,
    executeBatchOrder,
    BatchExecuteResult,
    reviewChange,
    type DetectedChange,
  } from '@/apis/orderPostApis';

  interface Block {
    split?: SplitPart[];
    change?: DetectedChange;
    auditRecords: import('@/types').SQLTesting[];
    auditVersion: number;
    needs_dba_input: boolean;
    // 列表和 Monaco 共用稳定 ID，删除明细时避免复用其他行的编辑器。
    uid: number;
    ddl_method: 'native' | 'gh-ost';
    source_id: string;
    data_base: string;
    table: string;
    errCount: number;
    dbList: string[];
    file: string;
  }

  let blockSeq = 0;

  const newBlock = (): Block => ({
    uid: blockSeq++,
    auditRecords: [],
    auditVersion: 0,
    needs_dba_input: false,
    ddl_method: 'native',
    source_id: '',
    data_base: '',
    table: '',
    errCount: 0,
    dbList: [],
    file: '',
  });

  const text = ref('');
  const backup = ref(0);
  const txMode = ref(0);
  const posting = ref(false);
  const loadingBatch = ref(false);
  const executing = ref(false);

  const blocks = ref<Block[]>([]);

  const editorRefs = ref<Record<number, any>>({});
  const setEditorRef = (el: any, uid: number) => {
    if (el) editorRefs.value[uid] = el;
    else delete editorRefs.value[uid];
  };

  const findBlock = (uid: number) => blocks.value.find((b) => b.uid === uid);

  const planRefs = ref<Record<number, InstanceType<typeof ExecutionPlan>>>({});
  const setPlanRef = (el: any, uid: number) => {
    if (el) planRefs.value[uid] = el;
    else delete planRefs.value[uid];
  };
  const engines = ref<EngineDescriptor[]>([]);
  const blockEngine = (b: Block) =>
    engines.value.find(
      (engine) => engine.db_type === dbTypeMap.value[b.source_id],
    );
  const mixed = computed(
    () =>
      new Set(blocks.value.map((b) => b.source_id).filter(Boolean)).size > 1 ||
      new Set(
        blocks.value.flatMap((b) =>
          b.change ? [b.change.change_category] : [],
        ),
      ).size > 1,
  );
  const submitted = ref('');
  const revision = computed(() =>
    blocks.value.map((b) => `${b.uid}:${b.auditVersion}`).join(','),
  );
  const alreadySubmitted = computed(
    () => !!submitted.value && submitted.value === revision.value,
  );
  const hasMySQL = computed(() =>
    blocks.value.some((b) => blockEngine(b)?.kind === 'mysql'),
  );
  const canUseTransaction = computed(() =>
    blocks.value.some(
      (b) =>
        b.change?.type === 1 &&
        ['mysql', 'postgres'].includes(blockEngine(b)?.kind || ''),
    ),
  );
  const supportsGhost = (b: Block) =>
    b.change?.type === 0 &&
    engines.value.some(
      (engine) =>
        engine.db_type === dbTypeMap.value[b.source_id] &&
        engine.online_schema_change,
    );

  const sourceOptions = ref<{ label: string; value: string }[]>([]);
  // source_id → db_type，供判断该明细是不是 MongoDB（决定提示条与 table 提取）
  const accessMap = ref<Record<string, string | undefined>>({});
  const dbTypeMap = ref<Record<string, number>>({});

  const statusMap: Record<number, { txt: string; color: string }> = {
    0: { txt: '已驳回', color: 'red' },
    1: { txt: '执行成功', color: 'green' },
    2: { txt: '审核中', color: 'blue' },
    3: { txt: '执行中', color: 'blue' },
    4: { txt: '执行失败', color: 'red' },
    5: { txt: '等待执行', color: 'orange' },
    6: { txt: '已撤回', color: 'default' },
  };

  const batchColumns = [
    { title: '工单号', dataIndex: 'work_id', key: 'work_id' },
    { title: '依赖工单', dataIndex: 'dependency', key: 'dependency' },
    { title: '数据源', dataIndex: 'source', key: 'source' },
    { title: '目标库', dataIndex: 'data_base', key: 'data_base' },
    { title: 'DB类型', dataIndex: 'change_engine', key: 'change_engine' },
    {
      title: '具体操作',
      dataIndex: 'change_operation',
      key: 'change_operation',
    },
    { title: '风险等级', key: 'risk_level', dataIndex: 'risk_level' },
    { title: '状态', key: 'status' },
    { title: '提交时间', dataIndex: 'date', key: 'date' },
    { title: '执行时间', dataIndex: 'execute_time', key: 'execute_time' },
  ];

  const batchRef = reactive<tableRef>({
    col: batchColumns as any,
    data: [] as any[],
    pageCount: 0,
    hidePagination: true,
    resizable: true,
  });
  const execResults = ref<BatchExecuteResult[]>([]);
  const batchId = ref('');
  const loadedId = ref('');
  const pending = computed(() => batchRef.data.filter((row) => row.status !== 1));
  const productionBatch = computed(() => pending.value.some((row) => row.production_approver));
  const batchReady = computed(() =>
    !loadingBatch.value && loadedId.value === batchId.value && pending.value.length > 0 &&
    pending.value.every((row) => row.status === 5 && !row.queue_state && row.delay !== 'none' &&
      (!row.production_approver || row.can_operate_order === true)),
  );
  const batchDeadline = computed(() => {
    if (!batchReady.value || !pending.value.every((row) => row.production_approver && row.approved_until)) return 0;
    return Math.min(...pending.value.map((row) => row.approved_until));
  });

  const draft = takeSplitDraft();
  const fetchSources = async () => {
    const { data } = await querySourceList('change');
    const map: Record<string, number> = {};
    if (data.code !== 1200 || !Array.isArray(data.payload)) return;
    sourceOptions.value = data.payload
      .filter((i) => i.batch_allowed)
      .map((i) => {
        accessMap.value[i.source_id] = i.access;
        map[i.source_id] = i.db_type ?? 0;
        const engine = engines.value.find((e) => e.db_type === i.db_type);
        return {
          label: [i.source, engine?.name, i.access?.toUpperCase(), i.idc]
            .filter(Boolean)
            .join(' · '),
          value: i.source_id,
        };
      });
    dbTypeMap.value = map;
    if (!sourceOptions.value.length) return;
    addBlock();
    if (draft) {
      if (!sourceOptions.value.some((s) => s.value === draft.source)) {
        message.error('数据源已不可用，请重新选择');
        return;
      }
      text.value = draft.text;
      backup.value = draft.backup;
      const b = blocks.value[0];
      b.source_id = draft.source;
      b.data_base = draft.database;
      b.dbList = [draft.database];
      await expandBlock(b, draft.parts);
    }
  };

  const invalidateBlock = (b: Block) => {
    b.auditVersion++;
    b.change = undefined;
    b.split = undefined;
    b.auditRecords = [];
    b.errCount = 0;
    b.ddl_method = 'native';
    planRefs.value[b.uid]?.clear();
  };

  const isMongoBlock = (b: Block) => dbTypeMap.value[b.source_id] === 2;

  const onSourceChange = async (b: Block) => {
    invalidateBlock(b);
    b.needs_dba_input = false;
    b.data_base = '';
    b.table = '';
    b.dbList = [];
    if (!b.source_id) return;
    const source = b.source_id;
    const { data } = await querySchemaList(b.source_id, true);
    if (source === b.source_id && data.code === 1200)
      b.dbList = data.payload as string[];
  };

  const loadBlockFile = async (file: File, uid: number) => {
    const b = findBlock(uid);
    if (!b) return false;
    try {
      const sql = await readSQLFile(file);
      editorRefs.value[uid]?.ChangeEditorText(sql);
      b.file = file.name;
      if (b.source_id && b.data_base) checkBlock(uid, sql);
    } catch (e) {
      message.error((e as Error).message);
    }
    return false;
  };

  const addBlock = () => blocks.value.push(newBlock());

  const removeBlock = (i: number) => blocks.value.splice(i, 1);

  const checkBlock = async (uid: number, sql: string) => {
    const b = findBlock(uid);
    if (!b) return;
    if (!b.source_id || !b.data_base) {
      message.warning('请选择数据源与目标库');
      return;
    }
    if (!sql.trim()) return;
    if (hasPlaceholders(sql)) {
      message.warning('请先填写模板中的参数');
      return;
    }
    const source = b.source_id,
      database = b.data_base;
    const content = editorRefs.value[uid]?.GetValue();
    if (sql !== content) return;
    const version = ++b.auditVersion;
    b.change = undefined;
    b.split = undefined;
    b.auditRecords = [];
    try {
      const { data } = await reviewChange({
        source_id: source,
        data_base: database,
        needs_dba_input: b.needs_dba_input,
        sql,
      });
      if (
        version !== b.auditVersion ||
        source !== b.source_id ||
        database !== b.data_base ||
        content !== editorRefs.value[uid]?.GetValue()
      )
        return;
      if (
        data.code === 1200 &&
        data.payload?.split?.length &&
        !b.needs_dba_input
      ) {
        b.split = data.payload.split;
        b.errCount = 0;
        return;
      }
      if (
        data.code !== 1200 ||
        !data.payload?.change ||
        !Array.isArray(data.payload.records) ||
        (!b.needs_dba_input && !data.payload.records.length)
      ) {
        b.errCount = 1;
        return;
      }
      b.change = data.payload.change;
      b.auditRecords = data.payload.records;
      b.errCount = b.auditRecords.filter(isBlockingAuditRecord).length;
    } catch {
      if (version === b.auditVersion) b.errCount = 1;
    }
  };

  const checking = ref(false);
  const checkAll = async () => {
    if (checking.value || posting.value) return;
    const snapshot = blocks.value.map((b) => ({
      uid: b.uid,
      sql: editorRefs.value[b.uid]?.GetValue() || '',
      version: b.auditVersion,
    }));
    if (
      blocks.value.some((b) => !b.source_id || !b.data_base) ||
      snapshot.some((s) => !s.sql.trim())
    ) {
      message.error('请先填写每条明细的数据源、目标库和变更内容');
      return;
    }
    checking.value = true;
    try {
      for (const item of snapshot) {
        if (findBlock(item.uid)?.auditVersion === item.version)
          await checkBlock(item.uid, item.sql);
      }
    } finally {
      checking.value = false;
    }
  };
  const moveBlock = (i: number, offset: number) => {
    const [b] = blocks.value.splice(i, 1);
    blocks.value.splice(i + offset, 0, b);
  };
  const expandBlock = async (b: Block, parts: SplitPart[]) => {
    const index = blocks.value.indexOf(b);
    if (index < 0 || !parts.length) return;
    if (blocks.value.length + parts.length - 1 > 50) {
      message.error('拆分后超过 50 条，请分项目提交');
      return;
    }
    const rows = parts.map(() => ({
      ...newBlock(),
      source_id: b.source_id,
      data_base: b.data_base,
      dbList: b.dbList,
    }));
    blocks.value.splice(index, 1, ...rows);
    await nextTick();
    rows.forEach((row, i) =>
      editorRefs.value[row.uid]?.ChangeEditorText(parts[i].sql),
    );
    for (const [i, row] of rows.entries()) {
      const live = findBlock(row.uid);
      if (
        live &&
        live.source_id === b.source_id &&
        live.data_base === b.data_base &&
        !live.needs_dba_input
      )
        await checkBlock(row.uid, parts[i].sql);
    }
  };
  // 影响行数和审核结果依赖目标库，切换后重新检测。
  const recheckBlock = (b: Block) => {
    invalidateBlock(b);
    if (!b.source_id || !b.data_base) return;
    const sql = editorRefs.value[b.uid]?.GetValue() || '';
    if (sql.trim()) checkBlock(b.uid, sql);
  };

  const postBatch = async () => {
    if (
      checking.value ||
      posting.value ||
      alreadySubmitted.value ||
      !blocks.value.length
    )
      return;
    if (
      blocks.value.some(
        (b) =>
          !sourceOptions.value.some((s) => s.value === b.source_id) ||
          !b.data_base,
      )
    ) {
      message.error('每条明细都需要选择数据源与目标库');
      return;
    }
    const items = blocks.value.map((b) => {
      const sql = editorRefs.value[b.uid]?.GetValue() || '';
      return {
        type: b.change?.type,
        source_id: b.source_id,
        needs_dba_input:
          blockEngine(b)?.language === 'sql' && b.needs_dba_input,
        ddl_method: supportsGhost(b) ? b.ddl_method : 'native',
        data_base: b.data_base,
        file: b.file,
        sql,
        // MongoDB：工单的「表」字段用命令里的集合名，便于详情页与审计日志辨识
        table: b.table || (isMongoBlock(b) ? mongoCollection(sql) : ''),
      };
    });
    if (items.some((it) => it.sql.trim() === '')) {
      message.error('SQL 内容不能为空');
      return;
    }
    const checked = items.filter(
      (item): item is typeof item & { type: 0 | 1 } =>
        item.type === 0 || item.type === 1,
    );
    if (
      !checked.length ||
      checked.length !== items.length ||
      blocks.value.some((b) => b.errCount > 0 || b.split?.length)
    ) {
      message.error('请逐条检测并处理未通过的明细');
      return;
    }
    posting.value = true;
    try {
      const submittedRevision = revision.value;
      const { data } = await userPostBatchOrder({
        type: mixed.value ? undefined : checked[0].type,
        tx_mode: canUseTransaction.value ? txMode.value : 0,
        backup: hasMySQL.value ? backup.value : 0,
        delay: 'manual',
        text: text.value,
        items: checked,
      });
      if (data.code !== 1200) {
        message.error(data.text);
        return;
      }
      submitted.value = submittedRevision;
      message.success(`提交成功，批次号：${data.payload}`);
      batchId.value = data.payload as string;
      await loadBatch();
    } finally {
      posting.value = false;
    }
  };

  const loadBatch = async (clearResults = true) => {
    if (!batchId.value || loadingBatch.value) return;
    const id = batchId.value;
    loadingBatch.value = true;
    try {
      const { data } = await getBatchOrders(id);
      loadedId.value = id;
      if (data.code !== 1200) {
        message.error(data.text);
        batchRef.data = [];
        return;
      }
      const rows = data.payload || [];
      const firstIncomplete = rows.findIndex((row) => row.status !== 1);
      batchRef.data = rows.map((row, index) => ({
        blocked:
          firstIncomplete >= 0 && index > firstIncomplete && row.status === 5
            ? rows[firstIncomplete].work_id
            : '',
        ...row,
        dependency: index ? rows[index - 1].work_id : '',
      }));
      if (clearResults) execResults.value = [];
    } finally {
      loadingBatch.value = false;
    }
  };

  const doExecute = async (delay?: string) => {
    if (!batchReady.value || executing.value) return;
    executing.value = true;
    try {
      const { data } = delay
        ? await executeBatchOrder(loadedId.value, delay)
        : await executeBatchOrder(loadedId.value);
      if (data.code !== 1200) {
        message.error(data.text);
        return;
      }
      execResults.value = data.payload || [];
      await loadBatch(false);
    } finally {
      executing.value = false;
    }
  };

  onMounted(() => {
    getEngines().then(({ data }) => {
      engines.value = data.payload;
      return fetchSources();
    });
  });
</script>

<style scoped>
  .batch-lookup {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .batch-lookup .ant-input-affix-wrapper {
    flex: 1 1 240px;
    min-width: 0;
    max-width: 360px;
  }
  @media (max-width: 767px) {
    .batch-lookup .ant-input-affix-wrapper {
      flex-basis: 100%;
      max-width: none;
    }
  }

  /* 与「工单填写」左栏同样的处理：antd 默认表单项下间距 24px，而这里行高只有 32px，
   间距快赶上行高本身。压到 10px（本页控件区够宽，单选组本来就是一行，不需要再收紧） */
  :deep(.ant-form-item) {
    margin-bottom: 10px;
  }

  /* 明细左栏：a-row 是 flex + align-items:stretch，列本身拉满行高。
   把列改成纵向 flex 后，上传按钮用 margin-top:auto 贴到底部，
   左栏就不会在右边编辑器下方留出一块空白 */
  .block-side {
    display: flex;
    flex-direction: column;
  }

  /* 明细里的数据源/目标库下拉：宽度跟着左栏走（xl 下约 278px），
   但窄屏（<xl）左栏会整行铺满，没有这个上限下拉又会被拉到 800px+，
   所以封在 280px —— 与查询页（200px）、工单填写页（187px）同类下拉同一量级 */
  .block-select {
    width: 100%;
    max-width: 280px;
  }
  .block-upload {
    margin-top: auto;
  }

  /* 页面级动作条：与上方卡片同间距 */
  .batch-actions {
    position: sticky;
    bottom: 16px;
    z-index: 10;
    flex-wrap: wrap;
    gap: 12px;
    padding: 16px;
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 10px;
    box-shadow: var(--ui-shadow);
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-top: 16px;
  }
  @media (max-width: 767px) {
    .batch-actions {
      position: static;
      gap: 8px;
      padding: 12px;
    }
  }
</style>
