<template>
  <PageHeader
    :title="$t('order.apply.commit.title')"
    :sub-title="$t('order.apply.commit.desc')"
  ></PageHeader>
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
                @change="fetchTable"
              >
                <a-select-option v-for="i in orderProfileArch.db" :key="i"
                  >{{ i }}
                </a-select-option>
              </a-select>
            </a-form-item>
            <!-- Redis 没有表概念，目标库下面直接就是键 -->
            <a-form-item v-if="dbType !== 3" :label="$t('common.table.table')">
              <a-select
                v-model:value="orderItems.table"
                :dropdown-match-select-width="false"
                show-search
              >
                <a-select-option v-for="i in orderProfileArch.table" :key="i"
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
            <a-form-item :label="$t('order.profile.exec')">
              <a-radio-group v-model:value="execMode" name="execMode">
                <a-radio value="now">{{ $t('order.exec.now') }}</a-radio>
                <a-radio value="schedule">{{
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
            <a-form-item :label="$t('order.profile.roll')">
              <a-radio-group
                v-model:value="orderItems.backup"
                name="radioGroup"
              >
                <a-radio :value="1">{{ $t('common.yes') }}</a-radio>
                <a-radio :value="0">{{ $t('common.no') }}</a-radio>
              </a-radio-group>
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
            <a-space wrap :size="8">
              <a-button
                v-if="dbType !== 3"
                size="small"
                :loading="loadingTblBtn"
                @click="fetchTableArch"
                >{{ $t('order.apply.table.info') }}</a-button
              >
            </a-space>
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
              :disabled="enabled"
              @click="postOrder"
              >{{ $t('common.commit') }}</a-button
            >
          </a-space>
        </a-card>
      </a-col>
      <a-col :xs="24" :xl="17">
        <a-card class="order-editor">
          <a-tabs v-model:activeKey="activeKey" class="order-editor-tabs">
            <template #rightExtra>
              <a-upload
                class="order-sql-import"
                accept=".sql,.txt"
                :show-upload-list="false"
                :before-upload="selectFile"
              >
                <a-button size="small" :title="$t('common.upload.formats')">
                  <template #icon><CloudUploadOutlined /></template>
                  {{ $t('common.upload.label') }}
                </a-button>
              </a-upload>
            </template>
            <a-tab-pane :key="1" :tab="$t('order.apply.tab.sql')" force-render>
              <a-spin :spinning="spin" :delay="100">
                <a-alert
                  v-if="dbType === 2"
                  type="info"
                  show-icon
                  style="margin-bottom: 8px"
                  :message="$t('order.apply.mongo.tips')"
                ></a-alert>
                <a-alert
                  v-else-if="dbType === 3"
                  type="info"
                  show-icon
                  style="margin-bottom: 8px"
                  :message="$t('order.apply.redis.tips')"
                ></a-alert>
                <div class="editor_border">
                  <Editor
                    ref="editor"
                    container-id="apply"
                    @get-values="testResults"
                    @change-content="() => (!enabled ? (enabled = true) : null)"
                  >
                  </Editor>
                </div>
                <br />
                <c-table :tbl-ref="sqlRef" row-key="sql"></c-table>
              </a-spin>
            </a-tab-pane>
            <!-- Redis 没有字段/索引：这两个页签只在 SQL / MongoDB / Doris 下出现 -->
            <a-tab-pane
              v-if="dbType !== 3"
              :key="2"
              :tab="$t('order.apply.tab.table')"
              force-render
            >
              <!-- 列宽有上限：内容超长截断显示（悬停看全文），列多则整体左右滚动 -->
              <c-table :tbl-ref="archRef" row-key="field"></c-table>
            </a-tab-pane>
            <a-tab-pane
              v-if="dbType !== 3"
              :key="3"
              :tab="$t('order.apply.tab.index')"
            >
              <c-table :tbl-ref="idxRef" row-key="IndexName">
                <template #bodyCell="{ column, text }">
                  <template v-if="column.dataIndex === 'NonUnique'">{{
                    text === 0 ? $t('common.yes') : $t('common.no')
                  }}</template>
                </template>
              </c-table>
            </a-tab-pane>
          </a-tabs>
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
  import {
    querySchemaList,
    queryTableList,
    queryTableArch,
    queryTimeline,
  } from '@/apis/source';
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

  const loadingTblBtn = ref(false);

  const loadingPostBtn = ref(false);

  const activeKey = ref(1);

  const spin = ref(false);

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

  const { col, orderItems, tableArch, indexArch } = JunoMixin();

  // 三张表：SQL 检测结果 / 表结构 / 索引（工单填写页：可拖列宽、截断内容悬停看全文）
  const sqlRef = reactive<tableRef>({
    col: col as any,
    data: [] as SQLTesting[],
    pageCount: 0,
    defaultPageSize: 10,
    resizable: true,
  });
  // 表结构/索引详情：列头由接口真实返回动态生成，列宽有上限——超长内容截断显示（悬停看全文）
  const archRef = reactive<tableRef>({
    col: tableArch as any,
    data: [],
    pageCount: 0,
    defaultPageSize: 10,
    resizable: true,
  });
  const idxRef = reactive<tableRef>({
    col: indexArch as any,
    data: [],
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

  const fetchTable = async (schema: string) => {
    // Redis 没有表：目标库下面直接是键，拉表列表/字段补全都没有意义
    if (dbType.value === 3) {
      return;
    }
    const { data } = await queryTableList(orderItems.source_id, schema);
    orderProfileArch.table = data.payload;
    fetchFields();
  };

  // 列头按接口真实返回的字段动态生成（SHOW FULL FIELDS / SHOW INDEX），不写死列集合；
  // 已知键给中文标题，其余直接用键名
  const fieldTitles: Record<string, string> = {
    field: t('order.table.field'),
    type: t('order.table.type'),
    collation: '字符集',
    null: t('order.table.isnull'),
    key: '键',
    default: t('order.table.default'),
    extra: '额外信息',
    privileges: '权限',
    comment: t('order.table.extra'),
  };
  const indexTitles: Record<string, string> = {
    Table: '所属表',
    NonUnique: t('order.table.isunique'),
    IndexName: t('order.table.index'),
    Seq: '序号',
    ColumnName: t('order.table.field'),
    IndexType: '索引类型',
  };
  // 每列宽度上限：超长内容按列宽截断显示（省略号 + 悬停 title 看全文），
  // 也避免 privileges / comment 这类长内容把表格撑到无限宽
  const fieldWidths: Record<string, number> = {
    field: 160,
    type: 150,
    collation: 160,
    null: 90,
    key: 80,
    default: 130,
    extra: 130,
    privileges: 180,
    comment: 220,
  };
  const indexWidths: Record<string, number> = {
    Table: 140,
    NonUnique: 90,
    IndexName: 160,
    Seq: 70,
    ColumnName: 300,
    IndexType: 120,
  };
  const columnsFrom = (
    rows: any[],
    titles: Record<string, string>,
    widths: Record<string, number>,
  ) =>
    Object.keys(rows[0] || {}).map((k) => ({
      title: titles[k] || k,
      dataIndex: k,
      width: widths[k] || 150,
    }));

  const fetchTableArch = async () => {
    loadingTblBtn.value = true;
    try {
      const { data } = await queryTableArch(orderItems);
      // 接口失败（没选库/表、没权限、连不上）时 payload 是 null：
      // 直接读 .rows 会抛，按钮只是转一下就没反应，用户看不到任何原因
      if (data.code !== 1200) {
        message.error(data.text);
        return;
      }
      const { rows, idx } = data.payload || {};
      if (rows?.length) {
        archRef.col = columnsFrom(rows, fieldTitles, fieldWidths) as any;
        fillTable(archRef, rows);
      }
      if (idx?.length) {
        idxRef.col = columnsFrom(idx, indexTitles, indexWidths) as any;
        fillTable(idxRef, idx);
      }
      // 集合没有文档时 rows/idx 都是空的，这时候说「成功」会把人带偏
      if (!rows?.length && !idx?.length) {
        message.warning(t('order.apply.table.empty'));
        return;
      }
      activeKey.value = 2;
      message.success(t('order.apply.table.info') + t('common.success'));
    } finally {
      loadingTblBtn.value = false;
    }
  };

  const testResults = useDebounceFn(async (sql: string) => {
    // SQL、MongoDB、Redis 都交给引擎审核：引擎按数据源的 kind 选方言，
    // MongoDB / Redis 走的是上游没有、本仓库自研的规则
    // （engine/internal/mongocheck、engine/internal/redischeck）
    if (sql.replace(/(^s*)|(s*$)/g, '').length == 0) {
      return;
    }
    spin.value = !spin.value;
    const { data } = await checkSQLS({
      source_id: orderItems.source_id,
      kind: orderItems.type,
      data_base: orderItems.data_base,
      sql: sql,
    } as SQLTestParams);
    let counter = 0;
    fillTable(sqlRef, data.payload || []);
    sqlRef.data.forEach((item: SQLTesting) => {
      if (isBlockingAuditRecord(item)) {
        counter++;
      }
    });

    enabled.value = counter !== 0;
    spin.value = !spin.value;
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
        wrapper.tx_mode = txMode.value;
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

    fetchSchema();
    fetchTimeline();
    fetchHighLight();

    route.query.remark === 'true'
      ? editor.value.ChangeEditorText(commonStore.sql)
      : null;

    window.onbeforeunload = function () {
      if (editor.value.GetValue() !== '') {
        return t('common.leave');
      }
    };
  });

  onBeforeRouteLeave((to, from, next) => {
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
  .order-editor-tabs :deep(.ant-tabs-nav-wrap) {
    flex: 0 1 auto;
  }
  .order-sql-import {
    margin-left: 20px;
  }
  .order-workspace {
    align-items: flex-start;
  }
</style>
