<template>
  <PageHeader :title="$t('order.apply.commit.title')"></PageHeader>
  <SQLFileDropZone
    v-slot="{ selectFile }"
    :show-picker="false"
    @file="loadSQLFile"
  >
    <a-row
      :gutter="[20, 20]"
      type="flex"
      justify="center"
      class="order-workspace"
    >
      <a-col :xs="24" :xl="7">
        <a-card :title="$t('common.apply.settings')" class="order-settings">
          <a-form
            layout="horizontal"
            label-align="left"
            :label-col="{ flex: '76px' }"
            :wrapper-col="{ flex: '1' }"
            :colon="false"
            ref="formRef"
            :model="orderItems"
            :rules="rules"
          >
            <a-form-item :label="$t('common.table.type')">
              <span>{{ orderItems.type === 0 ? 'DDL' : 'DML' }}</span>
            </a-form-item>
            <a-form-item :label="$t('common.table.env')">
              <span>{{ orderItems.idc }}</span>
            </a-form-item>
            <a-form-item :label="$t('common.table.source')">
              <span>{{ orderItems.source }}</span>
            </a-form-item>
            <a-form-item :label="$t('common.table.schema')" name="data_base">
              <a-select
                v-model:value="orderItems.data_base"
                :dropdown-match-select-width="false"
                show-search
                @change="onDatabaseChange"
              >
                <a-select-option v-for="i in orderProfileArch.db" :key="i"
                  >{{ i }}
                </a-select-option>
              </a-select>
            </a-form-item>
            <a-form-item :label="$t('common.table.remark')" name="text">
              <a-textarea
                v-model:value="orderItems.text"
                :rows="2"
                show-count
                allow-clear
              >
              </a-textarea>
            </a-form-item>
            <a-form-item v-if="currentEngine?.language === 'sql'">
              <a-checkbox v-model:checked="needsDBAInput">
                {{ $t('order.example.label') }}
              </a-checkbox>
              <a-typography-paragraph v-if="needsDBAInput" type="secondary">
                {{ $t('order.example.tips') }}
              </a-typography-paragraph>
            </a-form-item>
            <a-form-item :label="$t('order.profile.exec')">
              <a-radio-group v-model:value="execMode" name="execMode">
                <a-radio value="now" :disabled="needsDBAInput">{{
                  $t('order.exec.now')
                }}</a-radio>
                <a-radio value="schedule" :disabled="needsDBAInput">{{
                  $t('order.exec.schedule')
                }}</a-radio>
                <a-tooltip
                  :title="$t('order.exec.manual.tips')"
                  placement="top"
                >
                  <a-radio value="manual">{{
                    $t('order.exec.manual')
                  }}</a-radio>
                </a-tooltip>
              </a-radio-group>
              <a-date-picker
                v-if="execMode === 'schedule'"
                show-time
                style="margin-top: 8px; max-width: 100%"
                :disabled-date="disabledDate"
                :disabled-time="disabledTime"
                @ok="delayTime"
              />
            </a-form-item>
            <a-form-item
              v-if="currentEngine?.kind !== 'hbase'"
              :label="$t('order.profile.roll')"
            >
              <a-radio-group
                v-model:value="orderItems.backup"
                name="radioGroup"
              >
                <a-radio :value="1">{{ $t('common.yes') }}</a-radio>
                <a-radio :value="0">{{ $t('common.no') }}</a-radio>
              </a-radio-group>
            </a-form-item>
            <a-form-item
              v-if="orderItems.type === 0 && supportsGhost"
              :label="$t('order.ddl.method')"
            >
              <a-select v-model:value="ddlMethod">
                <a-select-option value="native">{{
                  $t('order.ddl.native')
                }}</a-select-option>
                <a-select-option value="gh-ost">gh-ost</a-select-option>
              </a-select>
            </a-form-item>
            <!-- 工单级事务模式：开启后本工单 DML 强制走事务（整体提交/回滚），
               优先级高于规则集配置。仅 SQL 类数据源的 DML 工单可选 -->
            <a-form-item
              v-if="orderItems.type === 1 && (dbType === 0 || dbType === 1)"
              :label="$t('order.tx')"
            >
              <a-tooltip :title="$t('order.tx.tips')" placement="right">
                <a-radio-group v-model:value="txMode" name="txMode">
                  <a-radio :value="1">{{ $t('common.yes') }}</a-radio>
                  <a-radio :value="0">{{ $t('common.no') }}</a-radio>
                </a-radio-group>
              </a-tooltip>
            </a-form-item>
          </a-form>
          <a-space direction="vertical" :size="8" style="width: 100%">
            <a-typography-text
              v-if="orderItems.file"
              type="secondary"
              :title="orderItems.file"
              style="
                display: block;
                width: 100%;
                overflow: hidden;
                text-overflow: ellipsis;
                white-space: nowrap;
              "
            >
              {{ orderItems.file }}
            </a-typography-text>
            <a-button
              type="primary"
              block
              :loading="loadingPostBtn"
              :disabled="enabled && !needsDBAInput"
              @click="postOrder"
              >{{ $t('common.commit') }}</a-button
            >
          </a-space>
        </a-card>
      </a-col>
      <a-col :xs="24" :xl="17">
        <a-card class="order-editor">
          <div class="order-editor-toolbar">
            <strong>{{ $t('order.apply.tab.sql') }}</strong>
            <a-upload
              accept=".sql,.txt"
              :show-upload-list="false"
              :before-upload="selectFile"
            >
              <a-button size="small" :title="$t('common.upload.formats')">
                <template #icon><CloudUploadOutlined /></template
                >{{ $t('common.upload.label') }}
              </a-button>
            </a-upload>
          </div>
          <p v-if="currentEngine?.kind === 'hbase'">{{
            $t('order.apply.hbase.tips')
          }}</p>
          <a-spin :spinning="spin" :delay="100">
            <div class="editor_border">
              <Editor
                ref="editor"
                container-id="apply"
                :json-query="dbType === 5"
                @get-values="testResults"
                @change-content="
                  () => {
                    auditVersion++;
                    spin = false;
                    enabled = true;
                    sqlRef.data = [];
                    planRef?.clear();
                  }
                "
              >
                <template #actions>
                  <a-button
                    v-if="currentEngine?.explain"
                    :disabled="!orderItems.data_base"
                    @click="planRef?.show(editor.GetValue())"
                    >{{ $t('order.objects.plan') }}</a-button
                  >
                </template>
              </Editor>
            </div>
            <AuditResults :records="sqlRef.data" />
          </a-spin>
          <ExecutionPlan
            ref="planRef"
            :source-id="orderItems.source_id"
            :database="orderItems.data_base"
          />
          <ObjectInspector
            v-model="orderItems.table"
            :source-id="orderItems.source_id"
            :database="orderItems.data_base"
            :engine="currentEngine"
          />
          <br />
          <a-steps size="small" progress-dot>
            <a-step
              v-for="i in orderProfileArch.timeline"
              :key="i.desc"
              :title="i.desc"
              status="process"
            >
              <template #subTitle>
                <a-tooltip placement="top">
                  <template #title>
                    <span
                      >{{ $t('common.relevant') }}:
                      {{ i.auditor.join(' ') }}</span
                    >
                  </template>
                  {{ checkStepState(i.type) }}
                </a-tooltip>
              </template>
              <!-- <template v-slot:description>{{ $t('common.relevant') }}: {{ i.auditor.join(' ') }}</template> -->
            </a-step>
          </a-steps>
        </a-card>
      </a-col>
    </a-row>
  </SQLFileDropZone>
</template>

<script lang="ts" setup>
  import Editor from '@/components/editor/editor.vue';
  import { getEngines, type EngineDescriptor } from '@/apis/engines';
  import AuditResults from '@/components/objectInspector/auditResults.vue';
  import ObjectInspector from '@/components/objectInspector/objectInspector.vue';
  import ExecutionPlan from '@/components/objectInspector/executionPlan.vue';
  import { CloudUploadOutlined } from '@ant-design/icons-vue';
  import SQLFileDropZone from '@/components/sqlFileDropZone/sqlFileDropZone.vue';
  import JunoMixin from '@/mixins/juno';
  import { onMounted, reactive, ref, onUnmounted, watch } from 'vue';
  import { tableRef } from '@/components/table';
  import { useRoute, onBeforeRouteLeave } from 'vue-router';
  import { SQLTesting } from '@/types';
  import { isBlockingAuditRecord } from '@/lib/dba';
  import FetchMixins from '@/mixins/fetch';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { querySchemaList, queryTimeline } from '@/apis/source';
  import dayjs, { Dayjs } from 'dayjs';
  import { App } from 'ant-design-vue';
  const { message, modal } = App.useApp();
  import {
    checkSQLS,
    SQLTestParams,
    userPostOrder,
  } from '@/apis/orderPostApis';
  import CommonMixins from '@/mixins/common';
  import { readSQLFile } from '@/lib';
  import router from '@/router';
  import { useCommonStore } from '@/store';
  import { useI18n } from 'vue-i18n';
  import { useDebounceFn } from '@vueuse/core';
  import { useSqlCompletion } from '@/components/editor/impl';

  const { t } = useI18n();

  // 标签列 7/24：6/24 时在 1366 窗口下只有 ~55px，而「执行方式」+ 冒号要 ~64px，
  // 会被 antd 裁掉（原有问题）。7/24 让 1366 下也有 ~68px；控件区仍有 165px+，
  // 1600 窗口下 207px 够「执行方式」两行排布

  const currentEngine = ref<EngineDescriptor>();
  const planRef = ref<InstanceType<typeof ExecutionPlan>>();

  const loadingPostBtn = ref(false);

  const spin = ref(false);
  const auditVersion = ref(0);

  const formRef = ref();

  const route = useRoute();

  const commonStore = useCommonStore();

  const enabled = ref(true);

  const { checkStepState } = CommonMixins();

  const rules = {
    data_base: [
      { required: true, message: t('common.check.source'), trigger: 'change' },
    ],
    text: [
      { required: true, message: t('common.check.text'), trigger: 'blur' },
    ],
  };

  const { col, orderItems } = JunoMixin();

  // 三张表：SQL 检测结果 / 表结构 / 索引（工单填写页：可拖列宽、截断内容悬停看全文）
  const sqlRef = reactive<tableRef>({
    col: col as any,
    data: [] as SQLTesting[],
    pageCount: 0,
    defaultPageSize: 10,
    resizable: true,
  });
  // 前端本地数据：总条数 = 数据条数（分页在表格内完成）
  const fillTable = (ref: any, rows: any[]) => {
    ref.data = rows;
    ref.pageCount = rows.length;
  };

  const { orderProfileArch, editor } = FetchMixins();

  // 数据源类型（2 = MongoDB、3 = Redis）：决定编辑器提示与审核方言
  const dbType = ref(0);

  const {
    nonFields,
    register: registerCompletion,
    dispose: disposeCompletion,
  } = useSqlCompletion();

  const disabledDate = (current: Dayjs) => {
    // Can not select days before today and today
    return current && current.valueOf() < dayjs().startOf('day').valueOf();
  };

  const disabledTime = (current: Dayjs) => {
    // 禁用当前时间之前的时间
    const now = dayjs();
    if (current && current.isSame(now, 'day')) {
      return {
        disabledHours: () => range(0, now.hour()),
        disabledMinutes: (hour: number) => {
          if (hour === now.hour()) {
            return range(0, now.add(10, 'minute').minute());
          }
          return [];
        },
        disabledSeconds: (hour: number, minute: number) => {
          if (hour === now.hour() && minute === now.minute()) {
            return range(0, now.second());
          }
          return [];
        },
      };
    }
    return {};
  };

  const range = (start: number, end: number) => {
    const result = [] as number[];
    for (let i = start; i < end; i++) {
      result.push(i);
    }
    return result;
  };

  // 执行方式（提交时决定）：now=审批通过即执行、schedule=定时执行、manual=人工执行。
  // 后端只认 orderItems.delay：'none' / 'YYYY-MM-DD HH:mm' / 'manual'
  const execMode = ref('now');

  // 工单级事务模式（默认关闭）：仅 DML + SQL 类数据源显示，提交时随工单落库
  const txMode = ref(0);
  const ddlMethod = ref<'native' | 'gh-ost'>('native');
  const supportsGhost = ref(false);
  const needsDBAInput = ref(false);
  watch(needsDBAInput, (value) => {
    if (value) execMode.value = 'manual';
    auditVersion.value++;
    spin.value = false;
    enabled.value = true;
    fillTable(sqlRef, []);
  });

  watch(
    execMode,
    (v) => {
      if (v === 'now') orderItems.delay = 'none';
      else if (v === 'manual') orderItems.delay = 'manual';
      else orderItems.delay = ''; // 选完时间后再由 delayTime 填
    },
    { immediate: true },
  );

  const delayTime = (date: Dayjs) => {
    orderItems.delay = date.format('YYYY-MM-DD HH:mm');
  };

  const onDatabaseChange = () => {
    auditVersion.value++;
    spin.value = false;
    enabled.value = true;
    fillTable(sqlRef, []);
    if (dbType.value !== 3 && dbType.value !== 5) fetchFields();
  };

  const testResults = useDebounceFn(async (sql: string) => {
    // SQL、MongoDB、Redis 都交给引擎审核：引擎按数据源的 kind 选方言，
    // MongoDB / Redis 走的是上游没有、本仓库自研的规则
    // （engine/internal/mongocheck、engine/internal/redischeck）
    if (needsDBAInput.value || !sql.trim()) {
      return;
    }
    const version = ++auditVersion.value;
    spin.value = true;
    const source = orderItems.source_id;
    const database = orderItems.data_base;
    const content = editor.value.GetValue();
    try {
      const { data } = await checkSQLS({
        source_id: source,
        kind: orderItems.type,
        data_base: database,
        sql,
      } as SQLTestParams);
      if (
        version !== auditVersion.value ||
        source !== orderItems.source_id ||
        database !== orderItems.data_base ||
        content !== editor.value.GetValue()
      )
        return;
      if (data.code !== 1200) {
        enabled.value = true;
        return;
      }
      fillTable(sqlRef, data.payload || []);
      enabled.value = sqlRef.data.some(isBlockingAuditRecord);
    } catch {
      if (version === auditVersion.value) enabled.value = true;
    } finally {
      if (version === auditVersion.value) spin.value = false;
    }
  }, 200);

  // 从 MongoDB 命令里取集合名（命令形如 {"update":"users",...} → users）
  const mongoCollection = (text: string): string => {
    try {
      const obj = JSON.parse(text);
      const key = Object.keys(obj)[0];
      const v = obj[key];
      return typeof v === 'string' ? v : '';
    } catch {
      return '';
    }
  };

  // 从 Redis 命令里取键名（命令形如 SET user:1 alice → user:1）。
  // 只取第 2 段并剥掉引号：带空格的键需要完整解析引号，这里不值得为它写一个词法分析器。
  const redisKey = (text: string): string => {
    const m = text.trim().match(/^\S+\s+(\S+)/);
    return m ? m[1].replace(/^["']|["']$/g, '') : '';
  };

  const postOrder = () => {
    loadingPostBtn.value = !loadingPostBtn.value;
    formRef.value
      .validate()
      .then(async () => {
        let wrapper = Object.assign({}, orderItems);
        wrapper.sql = editor.value.GetValue();
        if (!wrapper.sql?.trim()) {
          message.error(t('order.example.sql.required'));
          return;
        }
        wrapper.needs_dba_input =
          currentEngine.value?.language === 'sql' && needsDBAInput.value;
        if (wrapper.needs_dba_input) wrapper.delay = 'manual';
        wrapper.tx_mode =
          currentEngine.value?.kind === 'hbase' ? 0 : txMode.value;
        if (currentEngine.value?.kind === 'hbase') wrapper.backup = 0;
        wrapper.ddl_method = ddlMethod.value;
        // 命令式数据源：工单的「表」字段用命令里的集合名 / 键名，
        // 便于详情页与审计日志辨识（Redis 取的是键名，不是真实的表）
        if (dbType.value === 2 && !wrapper.table) {
          wrapper.table = mongoCollection(wrapper.sql || '');
        } else if (dbType.value === 3 && !wrapper.table) {
          wrapper.table = redisKey(wrapper.sql || '');
        }
        orderProfileArch.timeline.forEach((item) => {
          wrapper.relevant = wrapper.relevant.concat(item.auditor);
        });
        await userPostOrder(wrapper);
        enabled.value = true;
      })
      .catch(() => {
        message.error(t('order.apply.form.commit'));
      })
      .finally(() => (loadingPostBtn.value = !loadingPostBtn.value));
  };

  // 上传 SQL 文件：在浏览器端直接读入编辑器（不落服务端、不新增上传接口），
  // 文件名随工单保存（core_sql_orders.file），便于审批时追溯 SQL 来源。
  // 类型/大小/是否文本的校验统一在 readSQLFile 内完成
  const loadSQLFile = async (file: File) => {
    try {
      const sql = await readSQLFile(file);
      editor.value.ChangeEditorText(sql);
      orderItems.file = file.name;
      enabled.value = true;
      // 载入后立即检测：选定目标库时才有检测意义，有错误级规则会直接禁用提交
      if (orderItems.data_base) testResults(sql);
    } catch (e) {
      message.error((e as Error).message);
    }
    return false; // 阻止组件自身上传（内容已进编辑器）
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
    const { data } = await querySchemaList(orderItems.source_id, true);
    orderProfileArch.db = data.payload;
  };

  const fetchTimeline = async () => {
    const { data } = await queryTimeline(orderItems.source_id, '');
    if (data.code === 5555) {
      // 该数据源没配审核流程，本页提交不了工单。
      // 原来直接 router.go(-1)：刷新/直接打开链接时没有可回退的历史，会跳到上一个站点或乱跳，
      // 页面上也不给任何解释。改成提示原因 + 回可操作的工单申请页（用 replace 避免后退又回到这页）
      message.error(data.text);
      router.replace('/apply/list');
      return;
    }
    orderProfileArch.timeline = data.payload;
  };

  onMounted(() => {
    orderItems.type = parseInt(route.query.type as string);
    orderItems.idc = route.query.idc as string;
    orderItems.source = route.query.source as string;
    orderItems.source_id = route.query.source_id as string;
    dbType.value = parseInt(route.query.db_type as string) || 0;

    getEngines().then(({ data }) => {
      currentEngine.value = data.payload.find(
        (engine) => engine.db_type === dbType.value,
      );
      supportsGhost.value = data.payload.some(
        (engine) =>
          engine.db_type === dbType.value && engine.online_schema_change,
      );
    });
    fetchSchema();
    fetchTimeline();
    if (dbType.value !== 5) fetchHighLight();

    route.query.remark === 'true'
      ? editor.value.ChangeEditorText(commonStore.sql)
      : null;

    window.onbeforeunload = function () {
      if (editor.value.GetValue() !== '') {
        return t('common.leave');
      }
    };
  });

  onBeforeRouteLeave((_to, _from, next) => {
    if (editor.value.GetValue() !== '') {
      modal.warning({
        content: t('common.leave'),
        onOk: () => {
          next();
        },
        // 点「取消」= 不离开，直接终止这次导航（原来写的是 router.go(11)，
        // 那是让浏览器历史前进 11 条，会跳到完全不相干的页面）
        onCancel: () => {
          next(false);
        },
        okCancel: true,
      });
    } else {
      next();
    }
  });

  onUnmounted(() => {
    window.onbeforeunload = null;
    disposeCompletion();
  });
</script>

<style scoped>
  .order-settings :deep(.ant-form-item) {
    margin-bottom: 12px;
  }
  .order-settings :deep(.ant-form-item-row) {
    flex-wrap: nowrap;
  }
  .order-settings :deep(.ant-form-item-control) {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .order-settings :deep(.ant-form-item-label) {
    padding: 0 8px 0 0;
  }
  .order-settings :deep(.ant-form-item-label > label) {
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  .order-settings :deep(.ant-radio-group) {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 12px;
  }
  .order-settings :deep(.ant-radio-wrapper) {
    margin-right: 0;
  }
  .order-settings :deep(.ant-card-head) {
    min-height: 44px;
    padding: 0 16px;
  }
  .order-settings :deep(.ant-card-head-title) {
    padding: 10px 0;
  }
  .order-settings :deep(.ant-card-body) {
    padding: 16px;
  }
  .order-editor {
    min-width: 0;
  }
  .order-editor-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 12px;
  }
  .order-editor-toolbar strong {
    font-size: 14px;
  }
  .order-audit {
    margin-top: 8px;
  }
  .order-audit :deep(.ant-collapse-content-box) {
    padding: 0 !important;
  }
  .order-workspace {
    align-items: flex-start;
  }
</style>
