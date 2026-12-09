<template>
  <section
    class="database-assistant"
    :class="{ compact }"
    aria-label="数据库 AI 助手"
  >
    <header class="assistant-toolbar">
      <div class="assistant-heading"
        ><svg
          class="heading-sparkle"
          viewBox="0 0 24 24"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="m12 3 2.5 6.5L21 12l-6.5 2.5L12 21l-2.5-6.5L3 12l6.5-2.5L12 3Z"
            stroke="currentColor"
            stroke-width="1.5"
            stroke-linejoin="round"
          /></svg
        ><strong>数据库 AI 助手</strong
        ><span class="safety-badge">仅生成与分析 · 不执行 SQL</span></div
      >
      <div class="header-actions">
        <a-button
          size="small"
          :disabled="streaming || busy || creatingSession"
          @click="newSession"
          ><PlusOutlined />新建对话</a-button
        >
        <button
          v-if="compact"
          type="button"
          class="icon-action"
          :aria-label="expanded ? '还原助手窗口' : '放大助手窗口'"
          :title="expanded ? '还原' : '放大'"
          :aria-pressed="expanded"
          @click="$emit('resize')"
          ><CompressOutlined v-if="expanded" /><ExpandOutlined v-else
        /></button>
        <button
          v-if="compact"
          type="button"
          class="icon-action"
          aria-label="关闭助手"
          @click="$emit('close')"
          ><CloseOutlined
        /></button>
      </div>
    </header>
    <div class="assistant-navigation">
      <nav class="task-tabs" aria-label="助手任务">
        <button
          v-for="item in taskItems"
          :key="item.value"
          type="button"
          :class="{ active: task === item.value }"
          :aria-pressed="task === item.value"
          :disabled="streaming"
          @click="chooseTask(item.value)"
          ><component :is="item.icon" />{{
            taskLabel(item.value, item.label)
          }}</button
        >
      </nav>
      <a-button
        type="text"
        size="small"
        class="history-toggle"
        :class="{ selected: historyOpen }"
        :disabled="streaming || busy"
        :aria-expanded="historyOpen"
        @click="historyOpen = !historyOpen"
        ><HistoryOutlined />历史</a-button
      >
    </div>
    <div v-if="historyOpen" class="session-panel">
      <a-select
        v-model:value="activeAssistantSession"
        :disabled="streaming || busy"
        placeholder="选择历史会话"
        aria-label="历史会话"
        @change="historyOpen = false"
        ><a-select-option
          v-for="session in sessions"
          :key="session.id"
          :value="session.id"
          >{{ session.title || '新会话' }} ·
          {{ session.rounds }}/100</a-select-option
        ></a-select
      >
      <div class="session-actions"
        ><a-button
          size="small"
          :disabled="!activeAssistantSession || streaming || busy"
          @click="clearContext"
          >清空上下文</a-button
        ><a-popconfirm
          title="删除此会话及消息、草稿？此操作不可恢复。"
          @confirm="removeSession"
          ><a-button
            size="small"
            danger
            :disabled="!activeAssistantSession || streaming || busy"
            >删除</a-button
          ></a-popconfirm
        ></div
      >
    </div>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      show-icon
      closable
      @close="error = ''"
    />
    <div v-if="task !== 'platform_help'" class="context-toolbar">
      <a-select
        :value="sourceId || undefined"
        class="source-picker"
        show-search
        option-filter-prop="label"
        :disabled="streaming"
        :options="sourceOptions"
        placeholder="选择授权数据源"
        aria-label="目标数据源"
        @change="
          (value: string) => {
            sourceId = String(value);
            sourceChanged();
          }
        "
      />
      <a-select
        :value="database || undefined"
        class="database-picker"
        show-search
        :disabled="streaming || !sourceId"
        :options="databases.map((value) => ({ value }))"
        placeholder="输入库名或 Schema"
        aria-label="目标数据库或 Schema"
        @change="
          (value: string) => {
            database = String(value);
            databaseChanged();
          }
        "
      />
      <button
        v-if="task === 'sql_generate' && database"
        type="button"
        class="context-toggle"
        :aria-expanded="contextOpen"
        @click="contextOpen = !contextOpen"
        ><DatabaseOutlined /><span>{{
          table || '选择目标' + targetLabel + '与参数'
        }}</span
        ><span class="context-action">{{
          contextOpen ? '收起' : '配置'
        }}</span></button
      >
    </div>
    <div
      ref="history"
      class="assistant-history"
      role="log"
      aria-label="会话历史"
      :aria-busy="streaming || busy"
    >
      <div v-if="contextOpen && task === 'sql_generate'" class="context-panel">
        <div class="assistant-controls">
          <label
            >{{ targetLabel
            }}<a-input
              v-if="isRedis"
              v-model:value="table"
              :disabled="streaming"
              placeholder="输入目标键名，可使用新键"
              aria-label="目标 Redis 键"
              @blur="tableChanged" /><a-select
              v-else
              v-model:value="table"
              show-search
              :disabled="streaming || !database"
              :options="tables.map((value) => ({ value }))"
              :placeholder="'选择目标' + targetLabel"
              :aria-label="'目标' + targetLabel"
              @change="tableChanged"
          /></label>
        </div>
        <p v-if="selectedSource" class="inline-hint">{{ engineHint }}</p>
        <div v-if="task === 'sql_generate'" class="generation-context">
          <label class="operation-label"
            >操作<a-select
              v-model:value="operation"
              :disabled="streaming"
              aria-label="生成操作"
              :options="operations"
          /></label>
          <a-select
            v-if="!isRedis && (operation === 'select' || operation === 'ddl')"
            v-model:value="selectedColumns"
            mode="multiple"
            :disabled="streaming || !fields.length"
            :options="
              fields.map((field) => ({
                value: field.field,
                label: field.field,
              }))
            "
            :placeholder="
              operation === 'ddl'
                ? '按顺序选择普通索引列'
                : '返回字段（不选则明确列出全部字段）'
            "
            aria-label="查询返回字段"
            class="column-picker"
          />
          <p v-if="operation === 'ddl'" class="inline-hint"
            >当前结构变更仅支持创建普通索引，请按索引顺序选择列。</p
          >
          <p
            v-if="operation !== 'ddl' && !isNativeCommand"
            class="inline-hint generation-hint"
            >缺少必填值或 UPDATE / DELETE 的 WHERE
            条件时仅追问，不猜测业务值。</p
          >
          <label v-if="isNativeCommand" class="modal-label">
            {{
              isRedis ? 'Redis 原生命令（可选）' : 'MongoDB JSON 命令（可选）'
            }}
            <a-textarea
              v-model:value="nativeCommand"
              :disabled="streaming"
              :auto-size="{ minRows: 2, maxRows: 4 }"
              :maxlength="16000"
              :placeholder="
                isRedis
                  ? '如 SET cache:example 明确的值；留空按 value 参数生成'
                  : '无字段校验规则时，请粘贴明确的 MongoDB JSON 命令'
              "
              :aria-label="isRedis ? 'Redis 原生命令' : 'MongoDB JSON 命令'"
            />
          </label>
          <a-collapse
            v-if="fields.length && operation !== 'ddl'"
            ghost
            v-model:active-key="fieldPanelKeys"
            class="field-collapse"
            ><a-collapse-panel
              key="fields"
              :header="`字段值与筛选条件 · ${fields.length} 个真实字段`"
            >
              <p class="inline-hint"
                >字段未提供与空字符串不同。可明确选择
                NULL；必填字段缺失时助手会追问。筛选条件采用等值匹配。</p
              >
              <div class="field-grid field-grid-heading"
                ><span>字段 / 类型</span><span>写入值</span
                ><span>筛选条件</span></div
              >
              <div
                v-for="field in fields"
                :key="field.field"
                class="field-grid"
              >
                <span class="field-name" :title="field.comment"
                  ><strong>{{ field.field }}</strong
                  ><span v-if="isRequired(field)" class="required-mark"> *</span
                  ><small
                    >{{ field.type
                    }}{{ field.comment ? ` · ${field.comment}` : '' }}</small
                  ></span
                >
                <div class="field-value"
                  ><a-select
                    v-model:value="valueModes[field.field]"
                    :disabled="streaming"
                    :aria-label="`${field.field} 写入方式`"
                    :options="valueModeOptions" /><a-input
                    v-if="valueModes[field.field] === 'value'"
                    v-model:value="values[field.field]"
                    :disabled="streaming"
                    :aria-label="`${field.field} 写入值`"
                    placeholder="输入值"
                /></div>
                <div class="field-value"
                  ><a-select
                    v-model:value="filterModes[field.field]"
                    :disabled="streaming"
                    :aria-label="`${field.field} 筛选方式`"
                    :options="valueModeOptions" /><a-input
                    v-if="filterModes[field.field] === 'value'"
                    v-model:value="filters[field.field]"
                    :disabled="streaming"
                    :aria-label="`${field.field} 筛选值`"
                    placeholder="等于"
                /></div>
              </div> </a-collapse-panel
          ></a-collapse>
        </div>
      </div>
      <div
        v-if="!messages.length && !drafts.length && !busy && !streaming"
        class="assistant-empty"
      >
        <div class="empty-sparkles" aria-hidden="true"
          ><svg viewBox="0 0 48 48" fill="none">
            <path
              d="m25 8 4.3 11.7L41 24l-11.7 4.3L25 40l-4.3-11.7L9 24l11.7-4.3L25 8Z"
              stroke="currentColor"
              stroke-width="2"
              stroke-linejoin="round"
            />
            <path
              d="m9 5 1.5 4.5L15 11l-4.5 1.5L9 17l-1.5-4.5L3 11l4.5-1.5L9 5ZM40 34l1.3 3.7L45 39l-3.7 1.3L40 44l-1.3-3.7L35 39l3.7-1.3L40 34Z"
              fill="currentColor"
            /></svg
        ></div>
        <h2>数据库 AI 助手</h2>
        <p
          >支持平台使用咨询、自然语言生成 SQL 与 SQL 分析优化。所有 SQL
          均经服务端脱敏与结构化校验还原，助手绝不直接执行 SQL
          或读取业务表数据。</p
        >
        <div class="empty-shortcuts"
          ><button
            v-for="item in taskItems"
            :key="item.value"
            type="button"
            @click="chooseTask(item.value, true)"
            ><component :is="item.icon" />{{
              taskLabel(item.value, item.label)
            }}</button
          ></div
        >
      </div>
      <article
        v-for="message in messages"
        :key="message.id"
        class="assistant-message"
        :class="message.role"
      >
        <div class="message-label">{{
          message.role === 'user' ? '你' : '数据库 AI 助手'
        }}</div>
        <div class="message-content">{{
          message.result?.answer || message.content
        }}</div>
        <a-alert
          v-if="
            message.result?.needs_input?.length ||
            message.result?.missing_fields?.length
          "
          type="info"
          :message="`请补充：${(message.result.needs_input || message.result.missing_fields || []).join('、')}`"
          class="result-note"
        />
        <a-alert
          v-for="(warning, index) in message.result?.warnings || []"
          :key="index"
          type="warning"
          :message="warning"
          class="result-note"
        />
        <div v-if="message.result?.citations?.length" class="citations"
          ><template
            v-for="citation in message.result.citations"
            :key="citation.path + citation.title"
            ><RouterLink
              v-if="isInternalPath(citation.path)"
              :to="citation.path"
              >{{ citation.title
              }}<small v-if="citation.version">
                · {{ citation.version }}</small
              ></RouterLink
            ></template
          ></div
        >
      </article>
      <article
        v-for="draft in drafts"
        :key="`${draft.id}:${draft.revision}`"
        class="draft-card"
      >
        <header
          ><strong>语句草稿</strong><a-tag>v{{ draft.revision }}</a-tag
          ><a-tag>{{ draft.operation }}</a-tag
          ><a-tag v-if="draft.submitted_work_id" color="green"
            >已提交 {{ draft.submitted_work_id }}</a-tag
          ></header
        >
        <p class="draft-target"
          >{{ sourceName(draft.source_id) }} / {{ draft.data_base }} /
          {{ draft.table }} · 审批流程 #{{ draft.flow_id }}</p
        >
        <a-textarea
          v-if="editing === draft.id"
          v-model:value="editSQL"
          class="sql-editor"
          :auto-size="{ minRows: 5, maxRows: 16 }"
          aria-label="编辑 SQL 草稿"
        />
        <pre v-else class="draft-sql">{{ draft.sql }}</pre>
        <a-space wrap :size="8">
          <a-button
            v-if="editing !== draft.id"
            size="small"
            @click="copySQL(draft.sql)"
            >复制语句</a-button
          >
          <template v-if="!draft.submitted_work_id"
            ><a-button
              v-if="editing !== draft.id"
              size="small"
              :disabled="streaming || busy"
              @click="beginEdit(draft)"
              >编辑</a-button
            ><template v-else
              ><a-button
                size="small"
                type="primary"
                :loading="busy"
                :disabled="
                  streaming || editSQL === draft.sql || !editSQL.trim()
                "
                @click="saveEdit(draft)"
                >保存新版本</a-button
              ><a-button size="small" :disabled="busy" @click="editing = ''"
                >取消编辑</a-button
              ></template
            ><a-button
              v-if="draft.operation !== 'select'"
              size="small"
              type="primary"
              :disabled="streaming || busy || editing !== ''"
              @click="prepareSubmit(draft)"
              >准备变更工单</a-button
            ></template
          >
          <RouterLink
            v-if="draft.submitted_work_id"
            :to="orderPath(draft.submitted_work_id)"
            >查看工单</RouterLink
          >
        </a-space>
      </article>
      <div
        v-if="streaming || busy"
        class="generation-status"
        role="status"
        aria-live="polite"
        ><a-spin size="small" />{{ streaming ? phase : '正在读取…' }}</div
      >
    </div>
    <div class="composer-region">
      <div v-if="task === 'sql_optimize'" class="explain-panel">
        <button
          type="button"
          class="explain-toggle"
          :aria-expanded="explainOpen"
          :aria-controls="promptId + '-explain'"
          @click="explainOpen = !explainOpen"
          >{{ explainOpen ? '−' : '+' }} 附上执行计划文本（可选）<span
            v-if="explain.trim()"
          >
            · 已附上</span
          ></button
        >
        <a-textarea
          v-if="explainOpen"
          :id="promptId + '-explain'"
          v-model:value="explain"
          :disabled="streaming"
          :auto-size="{ minRows: 2, maxRows: 4 }"
          aria-label="手工执行计划"
          placeholder="粘贴已有 EXPLAIN 文本，不会自动运行 EXPLAIN"
        />
      </div>
      <form class="assistant-composer" @submit.prevent="send">
        <label class="sr-only" :for="promptId">数据库问题、需求或 SQL</label>
        <a-textarea
          :id="promptId"
          v-model:value="input"
          :disabled="streaming"
          :auto-size="{ minRows: 3, maxRows: 6 }"
          :placeholder="inputPlaceholder"
          :maxlength="16000"
          @keydown="onEnter"
        />
        <div class="composer-actions"
          ><span>{{
            copyNotice || 'Enter 发送 · Shift+Enter 换行 · /clear 清空上下文'
          }}</span
          ><a-space :size="6"
            ><a-button v-if="streaming" size="small" danger @click="stop"
              >停止</a-button
            ><a-button
              type="primary"
              size="small"
              html-type="submit"
              :loading="streaming"
              :disabled="busy || !canSend"
              ><SendOutlined />发送</a-button
            ></a-space
          ></div
        >
      </form>
    </div>
    <a-modal
      v-model:open="submitOpen"
      title="确认提交变更工单"
      :confirm-loading="submitting"
      :mask-closable="false"
      ok-text="确认提交"
      @ok="confirmSubmit"
    >
      <template v-if="submitTarget"
        ><a-alert
          type="info"
          message="提交后进入现有人工审批与人工执行流程。助手不会执行 SQL。"
          show-icon /><a-descriptions
          size="small"
          :column="1"
          class="submit-target"
          ><a-descriptions-item label="数据源">{{
            sourceName(submitTarget.source_id)
          }}</a-descriptions-item
          ><a-descriptions-item label="数据库">{{
            submitTarget.data_base
          }}</a-descriptions-item
          ><a-descriptions-item label="流程"
            >#{{ submitTarget.flow_id }}</a-descriptions-item
          ><a-descriptions-item label="草稿版本"
            >v{{ submitTarget.revision }}</a-descriptions-item
          ></a-descriptions
        ><label class="modal-label"
          >工单说明<a-input
            v-model:value="orderTitle"
            :maxlength="200"
            placeholder="说明业务目的与变更范围" /></label
        ><a-checkbox v-model:checked="needsDBAInput"
          >此 SQL 是示例，需 DBA 补充真实 SQL 并重新审批</a-checkbox
        ><pre class="draft-sql submit-sql">{{ submitTarget.sql }}</pre
        ><a-alert
          v-if="submitError"
          type="error"
          :message="submitError"
          show-icon
      /></template>
    </a-modal>
  </section>
</template>

<script lang="ts" setup>
  import {
    computed,
    nextTick,
    onMounted,
    onUnmounted,
    ref,
    useId,
    watch,
  } from 'vue';
  import { RouterLink } from 'vue-router';
  import {
    PlusOutlined,
    ExpandOutlined,
    CompressOutlined,
    CloseOutlined,
    HistoryOutlined,
    DatabaseOutlined,
    SendOutlined,
    QuestionCircleOutlined,
    ThunderboltOutlined,
    CodeOutlined,
  } from '@ant-design/icons-vue';
  import {
    activeAssistantSession,
    createSubmissionKey,
    getAssistantSources,
    getAssistantMetadata,
    listSessions,
    createSession,
    getSession,
    deleteSession,
    clearSession,
    stopSession,
    revealDraft,
    reviseDraft,
    submitDraft,
    sendAssistantTurn,
    type AssistantTask,
    type Operation,
    type AssistantSource,
    type Field,
    type Session,
    type AssistantMessage,
    type Draft,
  } from '@/apis/assistant';
  const props = withDefaults(
    defineProps<{
      compact?: boolean;
      expanded?: boolean;
      context?: {
        source?: string;
        source_id?: string;
        dataBase?: string;
        tables?: string[];
        sql?: string;
      };
    }>(),
    { compact: false, expanded: false },
  );
  defineEmits<{ close: []; resize: [] }>();
  const historyOpen = ref(false),
    contextOpen = ref(false),
    explainOpen = ref(false),
    fieldPanelKeys = ref<string[]>([]);
  const taskItems = [
    {
      value: 'platform_help' as AssistantTask,
      label: '平台使用',
      icon: QuestionCircleOutlined,
    },
    {
      value: 'sql_optimize' as AssistantTask,
      label: '优化 SQL',
      icon: ThunderboltOutlined,
    },
    {
      value: 'sql_generate' as AssistantTask,
      label: '生成 SQL',
      icon: CodeOutlined,
    },
  ];
  function taskLabel(value: AssistantTask, label: string) {
    if (!isNativeCommand.value || value === 'platform_help') return label;
    return value === 'sql_generate' ? '生成命令' : '分析命令';
  }
  function chooseTask(value: AssistantTask, configure = false) {
    task.value = value;
    contextOpen.value = configure && value !== 'platform_help';
    nextTick(() => document.getElementById(promptId)?.focus());
  }
  const promptId = `assistant-prompt-${useId()}`;
  const sessions = ref<Session[]>([]),
    messages = ref<AssistantMessage[]>([]),
    drafts = ref<Draft[]>([]);
  const sources = ref<AssistantSource[]>([]),
    databases = ref<string[]>([]),
    tables = ref<string[]>([]),
    fields = ref<Field[]>([]);
  const task = ref<AssistantTask>('platform_help'),
    operation = ref<Operation>('select');
  const sourceId = ref(''),
    database = ref(''),
    table = ref(''),
    input = ref(''),
    explain = ref('');
  const nativeCommand = ref('');
  const selectedColumns = ref<string[]>([]),
    values = ref<Record<string, string>>({}),
    filters = ref<Record<string, string>>({});
  type ValueMode = 'omit' | 'value' | 'null';
  const valueModes = ref<Record<string, ValueMode>>({}),
    filterModes = ref<Record<string, ValueMode>>({});
  const valueModeOptions = [
    { value: 'omit', label: '未提供' },
    { value: 'value', label: '填写值' },
    { value: 'null', label: 'NULL' },
  ];
  const busy = ref(false),
    creatingSession = ref(false),
    streaming = ref(false),
    phase = ref('正在准备…'),
    error = ref('');
  const history = ref<HTMLElement>(),
    editing = ref(''),
    editSQL = ref(''),
    copyNotice = ref('');
  const submitOpen = ref(false),
    submitting = ref(false),
    submitTarget = ref<Draft>(),
    orderTitle = ref(''),
    needsDBAInput = ref(false),
    submitError = ref('');
  let controller: AbortController | undefined,
    detailVersion = 0,
    metadataVersion = 0,
    mounted = true,
    preserveSessionBindings = false;
  let copyTimer: ReturnType<typeof setTimeout> | undefined;
  const submitKeys = new Map<string, string>();
  const selectedSource = computed(() =>
    sources.value.find((source) => source.source_id === sourceId.value),
  );
  const isRedis = computed(() => selectedSource.value?.kind === 'redis');
  const isMongo = computed(() => selectedSource.value?.kind === 'mongodb');
  const isNativeCommand = computed(() => isRedis.value || isMongo.value);
  const targetLabel = computed(() =>
    isRedis.value ? '键' : isMongo.value ? '集合' : '表',
  );
  const engineHint = computed(() => {
    if (isRedis.value)
      return '仅校验和生成命令，不读取键值；可填写新键。集群多键写入与代理写入不开放。';
    if (isMongo.value)
      return '仅读取集合校验规则和索引，不抽样文档；无字段规则时请提供明确的 JSON 命令。';
    if (selectedSource.value?.kind === 'postgres')
      return '支持单表查询、插入、带条件更新/删除及普通索引；优化保留原句并给出静态建议。';
    return '根据授权表结构生成与分析 SQL；仅接受通过安全校验的语法。';
  });
  const inputPlaceholder = computed(() => {
    if (task.value === 'platform_help')
      return '输入平台操作问题或脱敏后的报错…';
    if (task.value === 'sql_optimize')
      return isRedis.value
        ? '粘贴待分析的 Redis 原生命令…'
        : isMongo.value
          ? '粘贴待分析的 MongoDB JSON 命令…'
          : '粘贴待分析的 SQL…';
    return isRedis.value
      ? '描述操作，或填写 value:明确的值…'
      : '描述生成需求，缺少必填字段时将继续追问…';
  });
  const sourceOptions = computed(() =>
    sources.value.map((source) => ({
      value: source.source_id,
      label: source.source + ' · ' + source.kind,
      disabled: !source.supported,
    })),
  );
  const operations = computed(() => {
    const source = selectedSource.value;
    return [
      ...(source?.can_query
        ? [
            {
              value: 'select',
              label: isNativeCommand.value ? '读取命令' : '查询 SELECT',
            },
          ]
        : []),
      ...(source?.can_dml
        ? [
            {
              value: 'insert',
              label: isRedis.value
                ? '写入 SET'
                : isMongo.value
                  ? '新增文档'
                  : '新增 INSERT',
            },
            {
              value: 'update',
              label: isRedis.value
                ? '更新键值'
                : isMongo.value
                  ? '更新文档'
                  : '修改 UPDATE',
            },
            {
              value: 'delete',
              label: isRedis.value
                ? '删除键 DEL'
                : isMongo.value
                  ? '删除文档'
                  : '删除 DELETE',
            },
          ]
        : []),
      ...(source?.can_ddl ? [{ value: 'ddl', label: '结构变更 DDL' }] : []),
    ];
  });
  const canSend = computed(() => {
    if (streaming.value) return false;
    if (input.value.trim() === '/clear') return true;
    if (task.value === 'platform_help') return !!input.value.trim();
    if (!sourceId.value || !database.value || !selectedSource.value?.supported)
      return false;
    return task.value === 'sql_optimize'
      ? !!input.value.trim()
      : (!!table.value ||
          (isNativeCommand.value && !!nativeCommand.value.trim())) &&
          (!!input.value.trim() || !!nativeCommand.value.trim());
  });
  const messageOf = (err: unknown) =>
    err instanceof Error ? err.message : '请求失败，请重试';
  const sourceName = (id: string) =>
    sources.value.find((source) => source.source_id === id)?.source || id;
  const isInternalPath = (path: string) => /^\/(?!\/)[^:\\]*$/.test(path);
  const orderPath = (id: string) =>
    `/server/order/common/detail/${encodeURIComponent(id)}`;
  const isRequired = (field: Field) =>
    field.null?.toUpperCase() === 'NO' &&
    field.default == null &&
    !/auto_increment|generated/i.test(field.extra || '');
  const scrollBottom = () =>
    nextTick(() => {
      if (!history.value) return;
      const last = messages.value[messages.value.length - 1]?.result;
      history.value.scrollTop =
        contextOpen.value &&
        (last?.needs_input?.length || last?.missing_fields?.length)
          ? 0
          : history.value.scrollHeight;
    });
  async function refreshSessions() {
    sessions.value = await listSessions();
  }
  async function loadSession(id: string, expandMissing = false) {
    const version = ++detailVersion;
    messages.value = [];
    drafts.value = [];
    editing.value = '';
    error.value = '';
    if (!id) {
      busy.value = false;
      return;
    }
    busy.value = true;
    try {
      const detail = await getSession(id);
      const revealed = await Promise.allSettled(
        [...new Set((detail.drafts || []).map((draft) => draft.id))].map(
          (draftId) => revealDraft(id, draftId),
        ),
      );
      if (!mounted || version !== detailVersion) return;
      messages.value = detail.messages || [];
      const last = messages.value[messages.value.length - 1]?.result;
      if (
        last?.operation &&
        operations.value.some((item) => item.value === last.operation)
      )
        operation.value = last.operation;
      if (
        expandMissing &&
        task.value !== 'platform_help' &&
        (last?.needs_input?.length || last?.missing_fields?.length)
      ) {
        contextOpen.value = true;
        fieldPanelKeys.value = ['fields'];
      }
      drafts.value = revealed
        .filter(
          (result): result is PromiseFulfilledResult<Draft> =>
            result.status === 'fulfilled',
        )
        .map((result) => result.value);
      const failed = revealed.find((result) => result.status === 'rejected');
      if (failed?.status === 'rejected')
        error.value = `部分草稿无法读取：${messageOf(failed.reason)}`;
      scrollBottom();
    } catch (err) {
      if (mounted && version === detailVersion) error.value = messageOf(err);
    } finally {
      if (mounted && version === detailVersion) busy.value = false;
    }
  }
  watch(activeAssistantSession, (id) => {
    if (preserveSessionBindings) preserveSessionBindings = false;
    else resetTurnForm();
    void loadSession(id);
  });
  async function newSession() {
    if (busy.value || streaming.value || creatingSession.value) return;
    creatingSession.value = true;
    error.value = '';
    try {
      const session = await createSession();
      await refreshSessions();
      activeAssistantSession.value = session.id;
      historyOpen.value = false;
      contextOpen.value = false;
    } catch (err) {
      error.value = messageOf(err);
    } finally {
      creatingSession.value = false;
    }
  }
  async function clearContext() {
    busy.value = true;
    try {
      await clearSession(activeAssistantSession.value);
      resetTurnForm();
      await loadSession(activeAssistantSession.value);
      await refreshSessions();
    } catch (err) {
      error.value = messageOf(err);
    } finally {
      busy.value = false;
    }
  }
  async function removeSession() {
    busy.value = true;
    try {
      await deleteSession(activeAssistantSession.value);
      activeAssistantSession.value = '';
      await refreshSessions();
    } catch (err) {
      error.value = messageOf(err);
    } finally {
      busy.value = false;
    }
  }
  function resetTurnForm() {
    nativeCommand.value = '';
    input.value = '';
    explain.value = '';
    explainOpen.value = false;
    selectedColumns.value = [];
    values.value = {};
    filters.value = {};
    valueModes.value = Object.fromEntries(
      fields.value.map((field) => [field.field, 'omit']),
    );
    filterModes.value = Object.fromEntries(
      fields.value.map((field) => [field.field, 'omit']),
    );
    fieldPanelKeys.value = [];
    contextOpen.value = false;
  }
  function resetFields() {
    nativeCommand.value = '';
    fields.value = [];
    selectedColumns.value = [];
    values.value = {};
    filters.value = {};
    valueModes.value = {};
    filterModes.value = {};
  }
  async function sourceChanged() {
    const version = ++metadataVersion;
    database.value = '';
    table.value = '';
    databases.value = [];
    tables.value = [];
    resetFields();
    operation.value = (operations.value[0]?.value || 'select') as Operation;
    if (!sourceId.value) return;
    try {
      const result = await getAssistantMetadata(sourceId.value);
      if (version === metadataVersion) databases.value = result.databases || [];
    } catch (err) {
      if (version === metadataVersion) error.value = messageOf(err);
    }
  }
  async function databaseChanged() {
    const version = ++metadataVersion;
    table.value = '';
    tables.value = [];
    resetFields();
    contextOpen.value = task.value === 'sql_generate' && !!database.value;
    if (!database.value) return;
    try {
      const result = await getAssistantMetadata(sourceId.value, database.value);
      if (version === metadataVersion) tables.value = result.tables || [];
    } catch (err) {
      if (version === metadataVersion) error.value = messageOf(err);
    }
  }
  async function tableChanged() {
    const version = ++metadataVersion;
    resetFields();
    if (!table.value) return;
    try {
      const result = await getAssistantMetadata(
        sourceId.value,
        database.value,
        table.value,
      );
      if (version !== metadataVersion) return;
      fields.value = isRedis.value
        ? [
            {
              field: 'value',
              type: 'string',
              null: 'NO',
              default: null,
              extra: '',
              comment: '显式写入参数，未读取键值',
            },
          ]
        : result.fields || [];
      for (const field of fields.value) {
        valueModes.value[field.field] = 'omit';
        filterModes.value[field.field] = 'omit';
      }
    } catch (err) {
      if (version === metadataVersion) error.value = messageOf(err);
    }
  }
  const packValues = (
    modes: Record<string, ValueMode>,
    data: Record<string, string>,
  ) =>
    Object.fromEntries(
      Object.entries(modes)
        .filter(([, mode]) => mode !== 'omit')
        .map(([field, mode]) => [
          field,
          mode === 'null' ? null : (data[field] ?? ''),
        ]),
    );
  async function send() {
    if (!canSend.value || busy.value) return;
    error.value = '';
    const original = input.value;
    const sqlTask = task.value !== 'platform_help';
    const generateTask = task.value === 'sql_generate';
    const optimizeTask = task.value === 'sql_optimize';
    const turn = {
      task: task.value,
      message: original.trim(),
      source_id: sqlTask ? sourceId.value : '',
      data_base: sqlTask ? database.value : '',
      table: sqlTask ? table.value : '',
      operation: operation.value,
      sql: optimizeTask
        ? original.trim()
        : generateTask && isNativeCommand.value
          ? nativeCommand.value.trim()
          : '',
      explain: optimizeTask ? explain.value : '',
      values: generateTask ? packValues(valueModes.value, values.value) : {},
      filters: generateTask ? packValues(filterModes.value, filters.value) : {},
      select_columns: generateTask ? [...selectedColumns.value] : [],
    };
    if (turn.message === '/clear') {
      if (activeAssistantSession.value) await clearContext();
      else resetTurnForm();
      return;
    }
    streaming.value = true;
    phase.value = '正在校验权限与输入…';
    controller = new AbortController();
    let id = activeAssistantSession.value;
    try {
      if (!id) {
        const session = await createSession();
        id = session.id;
        preserveSessionBindings = true;
        activeAssistantSession.value = id;
      }
      input.value = '';
      await sendAssistantTurn(
        id,
        turn,
        (value: string) => {
          const labels: Record<string, string> = {
            checking: '正在校验权限与输入…',
            authorizing: '正在校验权限…',
            metadata: '正在读取表结构…',
            generating: '正在生成建议…',
            validating: '正在校验 SQL…',
            saving: '正在保存草稿…',
          };
          phase.value = labels[value] || '正在处理…';
        },
        controller.signal,
      );
      await loadSession(id, true);
      await refreshSessions();
    } catch (err) {
      if (!(err instanceof Error && err.name === 'AbortError')) {
        error.value = messageOf(err);
        input.value = original;
      }
      try {
        if (id) await loadSession(id);
        await refreshSessions();
      } catch {
        /* Keep the original generation error. */
      }
      if (!(err instanceof Error && err.name === 'AbortError'))
        error.value = messageOf(err);
    } finally {
      streaming.value = false;
      controller = undefined;
      scrollBottom();
    }
  }
  async function stop() {
    const id = activeAssistantSession.value;
    controller?.abort();
    try {
      if (id) await stopSession(id);
    } catch (err) {
      error.value = messageOf(err);
    }
  }
  function onEnter(event: KeyboardEvent) {
    if (
      event.key !== 'Enter' ||
      event.shiftKey ||
      event.ctrlKey ||
      event.metaKey ||
      event.altKey
    )
      return;
    event.preventDefault();
    if (event.isComposing || event.keyCode === 229 || event.repeat) return;
    void send();
  }
  function beginEdit(draft: Draft) {
    editing.value = draft.id;
    editSQL.value = draft.sql;
  }
  async function saveEdit(draft: Draft) {
    busy.value = true;
    error.value = '';
    try {
      await reviseDraft(activeAssistantSession.value, draft, editSQL.value);
      editing.value = '';
      await loadSession(activeAssistantSession.value);
    } catch (err) {
      error.value = messageOf(err);
    } finally {
      busy.value = false;
    }
  }
  async function copySQL(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      copyNotice.value = 'SQL 已复制';
      clearTimeout(copyTimer);
      copyTimer = setTimeout(() => {
        copyNotice.value = '';
      }, 2500);
    } catch {
      error.value = '浏览器未允许剪贴板写入，请选中 SQL 手工复制';
    }
  }
  function prepareSubmit(draft: Draft) {
    submitTarget.value = draft;
    orderTitle.value = '';
    needsDBAInput.value = false;
    submitError.value = '';
    submitOpen.value = true;
  }
  async function confirmSubmit() {
    const target = submitTarget.value;
    if (!target || submitting.value) return;
    if (!orderTitle.value.trim()) {
      submitError.value = '请填写工单说明';
      return;
    }
    submitting.value = true;
    submitError.value = '';
    const signature = JSON.stringify([
      target.id,
      target.revision,
      target.sql_hmac,
      orderTitle.value.trim(),
      needsDBAInput.value,
    ]);
    try {
      let key = submitKeys.get(signature);
      if (!key) {
        key = createSubmissionKey();
        submitKeys.set(signature, key);
      }
      await submitDraft(
        activeAssistantSession.value,
        target,
        orderTitle.value.trim(),
        key,
        needsDBAInput.value,
      );
      submitOpen.value = false;
      await loadSession(activeAssistantSession.value);
    } catch (err) {
      submitError.value = messageOf(err);
    } finally {
      submitting.value = false;
    }
  }
  onMounted(async () => {
    try {
      const [sourceResult] = await Promise.all([
        getAssistantSources(),
        refreshSessions(),
      ]);
      sources.value = sourceResult.sources || [];
      const context = props.context;
      const match = sources.value.find(
        (source) =>
          source.source_id === context?.source_id ||
          source.source === context?.source,
      );
      if (match) {
        sourceId.value = match.source_id;
        await sourceChanged();
        if (context?.dataBase) {
          database.value = context.dataBase;
          await databaseChanged();
        }
        if (context?.tables?.[0]) {
          table.value = context.tables[0];
          await tableChanged();
        }
      }
      if (context?.sql) {
        input.value = context.sql;
        task.value = 'sql_optimize';
        contextOpen.value = false;
      }
      if (activeAssistantSession.value)
        await loadSession(activeAssistantSession.value);
    } catch (err) {
      error.value = messageOf(err);
    }
  });
  onUnmounted(() => {
    mounted = false;
    detailVersion++;
    metadataVersion++;
    controller?.abort();
    clearTimeout(copyTimer);
  });
</script>

<style scoped>
  .database-assistant {
    display: flex;
    flex-direction: column;
    width: 100%;
    height: 100%;
    min-height: 0;
    min-width: 0;
    padding: 12px;
    gap: 9px;
    color: var(--ui-text);
    background: var(--ui-surface);
  }
  .assistant-toolbar,
  .assistant-heading,
  .header-actions,
  .assistant-navigation,
  .task-tabs,
  .composer-actions,
  .draft-card header {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .assistant-toolbar,
  .assistant-navigation,
  .composer-actions {
    justify-content: space-between;
    flex-shrink: 0;
  }
  .assistant-heading {
    gap: 7px;
    min-width: 0;
    flex-wrap: wrap;
  }
  .heading-sparkle {
    width: 17px;
    height: 17px;
    color: var(--ui-focus);
    flex-shrink: 0;
  }
  .assistant-heading strong {
    font-size: 14px;
    line-height: 1.5;
    white-space: nowrap;
    font-weight: 600;
  }
  .safety-badge {
    font-size: 10px;
    line-height: 1.8;
    white-space: nowrap;
    padding: 0 5px;
    border: 1px solid var(--ui-border);
    border-radius: 4px;
    color: var(--ui-text-muted);
    background: var(--ui-surface-2);
  }
  .header-actions {
    gap: 2px;
    flex-shrink: 0;
  }
  .header-actions :deep(.ant-btn) {
    padding-inline: 4px;
    font-size: 12px;
  }
  .icon-action {
    display: inline-flex;
    justify-content: center;
    align-items: center;
    width: 25px;
    height: 28px;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--ui-text-muted);
    border-radius: 5px;
    cursor: pointer;
  }
  .icon-action:hover {
    color: var(--ui-focus);
    background: var(--ui-accent-soft);
  }
  .assistant-navigation {
    gap: 8px;
    padding-bottom: 0;
  }
  .task-tabs {
    gap: 4px;
  }
  .task-tabs button,
  .empty-shortcuts button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    padding: 6px 10px;
    min-height: 30px;
    border: 1px solid var(--ui-border);
    border-radius: 5px;
    background: transparent;
    color: var(--ui-text-muted);
    font-size: 12px;
    cursor: pointer;
    transition:
      background 150ms ease,
      color 150ms ease;
  }
  .task-tabs button.active {
    background: var(--ui-focus);
    border-color: var(--ui-focus);
    color: #fff;
    font-weight: 500;
  }
  .task-tabs button:hover:enabled:not(.active),
  .empty-shortcuts button:hover {
    color: var(--ui-focus);
    background: var(--ui-accent-soft);
  }
  .task-tabs button:disabled {
    cursor: wait;
    opacity: 0.6;
  }
  .history-toggle {
    font-size: 12px;
    padding: 0 4px;
    color: var(--ui-text-muted);
  }
  .history-toggle.selected {
    color: var(--ui-focus);
  }
  .session-panel {
    display: flex;
    gap: 8px;
    align-items: center;
    padding: 9px;
    background: var(--ui-surface-2);
    border: 1px solid var(--ui-border);
    border-radius: 7px;
  }
  .session-panel :deep(.ant-select) {
    flex: 1;
    min-width: 0;
  }
  .session-actions {
    display: flex;
    gap: 5px;
  }
  .context-toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-shrink: 0;
    padding-bottom: 10px;
    border-bottom: 1px solid var(--ui-border);
  }
  .source-picker {
    width: 38%;
    min-width: 0;
  }
  .database-picker {
    width: 49%;
    min-width: 0;
  }
  .context-toggle {
    display: flex;
    align-items: center;
    width: 100%;
    gap: 7px;
    border: 0;
    background: transparent;
    color: var(--ui-text-muted);
    padding: 0 2px;
    font-size: 12px;
    text-align: left;
    cursor: pointer;
  }
  .context-toggle > span:nth-child(2) {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .context-action {
    color: var(--ui-focus);
  }
  .context-panel {
    padding: 12px;
    border: 1px solid var(--ui-border);
    border-radius: 8px;
    background: var(--ui-surface-2);
    margin-bottom: 14px;
    flex-shrink: 0;
  }
  .assistant-controls {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    margin-bottom: 10px;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  label :deep(.ant-select) {
    width: 100%;
  }
  .inline-hint,
  .draft-target,
  .composer-actions > span {
    margin: 0;
    font-size: 12px;
    line-height: 1.6;
    color: var(--ui-text-muted);
  }
  .assistant-history {
    flex: 1;
    min-height: 0;
    overflow: auto;
    display: flex;
    flex-direction: column;
    padding: 2px;
    scrollbar-gutter: stable;
  }
  .assistant-empty {
    flex: 1;
    min-height: 220px;
    display: flex;
    align-items: center;
    justify-content: center;
    flex-direction: column;
    padding: 24px 4px;
    text-align: center;
    color: var(--ui-text-muted);
  }
  .empty-sparkles {
    display: grid;
    place-items: center;
    width: 34px;
    height: 34px;
    color: var(--ui-focus);
    background: var(--ui-surface-2);
    border-radius: 8px;
    margin-bottom: 15px;
  }
  .empty-sparkles svg {
    width: 23px;
    height: 23px;
  }
  .assistant-empty h2 {
    color: var(--ui-text);
    margin: 0;
    font-size: 14px;
    line-height: 1.5;
    font-weight: 600;
  }
  .assistant-empty p {
    max-width: 300px;
    margin: 9px 0 18px;
    font-size: 12px;
    line-height: 1.7;
  }
  .empty-shortcuts {
    display: flex;
    align-items: center;
    justify-content: center;
    flex-wrap: wrap;
    gap: 7px;
  }
  .empty-shortcuts button {
    border-color: var(--ui-border);
    background: var(--ui-surface);
    padding: 5px 10px;
  }
  .generation-context {
    display: flex;
    align-items: end;
    gap: 8px;
    flex-wrap: wrap;
  }
  .generation-hint {
    flex-basis: 100%;
  }
  .operation-label {
    width: 170px;
  }
  .column-picker {
    flex: 1;
    min-width: 180px;
  }
  .field-collapse {
    width: 100%;
    border: 1px solid var(--ui-border);
    border-radius: 6px;
  }
  :deep(.ant-collapse-header) {
    padding: 7px 10px !important;
    font-size: 12px;
  }
  :deep(.ant-collapse-content-box) {
    padding: 8px 10px !important;
  }
  .field-grid {
    display: grid;
    grid-template-columns: minmax(120px, 1fr) minmax(130px, 1fr) minmax(
        130px,
        1fr
      );
    gap: 8px;
    padding: 6px 0;
    border-bottom: 1px solid var(--ui-border);
  }
  .field-grid-heading {
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  .field-name {
    min-width: 0;
    overflow-wrap: anywhere;
    font-size: 12px;
  }
  .field-name small {
    display: block;
    color: var(--ui-text-muted);
  }
  .required-mark {
    color: #d4380d;
  }
  .field-value {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }
  .assistant-message {
    flex-shrink: 0;
    margin: 0 0 12px;
    padding: 10px 12px;
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 7px;
  }
  .assistant-message.user {
    margin-left: 12%;
    background: var(--ui-accent-soft);
  }
  .message-label {
    color: var(--ui-text-muted);
    font-size: 12px;
    margin-bottom: 5px;
  }
  .message-content {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: 13px;
    line-height: 1.7;
  }
  .result-note {
    margin-top: 8px;
  }
  .citations {
    display: flex;
    flex-wrap: wrap;
    gap: 8px 12px;
    margin-top: 8px;
    font-size: 12px;
  }
  .draft-card {
    flex-shrink: 0;
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 7px;
    padding: 12px;
    margin-bottom: 12px;
  }
  .draft-target {
    margin: 7px 0;
    overflow-wrap: anywhere;
  }
  .draft-sql {
    max-height: 320px;
    overflow: auto;
    margin: 8px 0 10px;
    padding: 10px;
    font:
      12px/1.7 Consolas,
      monospace;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--ui-surface-2);
    border: 1px solid var(--ui-border);
    border-radius: 6px;
    color: var(--ui-text);
  }
  .sql-editor {
    font:
      12px/1.7 Consolas,
      monospace;
    margin: 8px 0;
  }
  .generation-status {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  .composer-region {
    flex-shrink: 0;
    margin: 0 -12px -12px;
    padding: 12px;
    border-top: 1px solid var(--ui-border);
  }
  .explain-panel {
    margin-bottom: 10px;
  }
  .explain-toggle {
    display: block;
    border: 0;
    padding: 2px 4px;
    color: var(--ui-text);
    background: transparent;
    font-size: 12px;
    cursor: pointer;
  }
  .explain-panel :deep(textarea) {
    margin-top: 8px;
    font-size: 12px;
  }
  .assistant-composer {
    flex-shrink: 0;
    display: flex;
    flex-direction: column;
    gap: 9px;
    border: 1px solid var(--ui-border);
    padding: 12px;
    border-radius: 9px;
    background: var(--ui-surface-2);
  }
  .assistant-composer:focus-within {
    border-color: var(--ui-focus);
  }
  .assistant-composer :deep(textarea.ant-input) {
    resize: none;
    border: 0;
    padding: 0;
    border-radius: 0;
    background: transparent;
    box-shadow: none;
    font-size: 13px;
    line-height: 1.7;
    color: var(--ui-text);
  }
  .assistant-composer :deep(textarea.ant-input:focus-visible) {
    outline: none;
  }
  .composer-actions {
    gap: 8px;
    align-items: end;
  }
  .composer-actions > span {
    font-size: 10px;
    line-height: 1.6;
  }
  .composer-actions :deep(.ant-btn) {
    font-size: 12px;
  }
  .submit-target {
    margin: 12px 0;
  }
  .modal-label {
    margin-bottom: 12px;
  }
  .submit-sql {
    margin-top: 12px;
    max-height: 260px;
  }
  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }
  .compact .field-grid {
    grid-template-columns: minmax(70px, 1fr) minmax(90px, 1fr) minmax(
        90px,
        1fr
      );
  }
  @media (max-width: 600px) {
    .database-assistant {
      padding: 12px;
      gap: 10px;
    }
    .assistant-heading {
      gap: 3px;
    }
    .assistant-heading strong {
      font-size: 13px;
    }
    .safety-badge {
      font-size: 9px;
    }
    .header-actions :deep(.ant-btn) {
      font-size: 11px;
      padding-inline: 2px;
    }
    .assistant-history {
      padding: 0;
    }
    .assistant-message.user {
      margin-left: 5%;
    }
    .field-grid {
      grid-template-columns: minmax(60px, 1fr) minmax(80px, 1fr) minmax(
          80px,
          1fr
        );
    }
    .context-panel {
      padding: 9px;
    }
    .task-tabs button {
      padding-inline: 8px;
    }
    .composer-actions > span {
      max-width: 70%;
    }
  }
  @media (max-width: 390px) {
    .assistant-heading .safety-badge {
      font-size: 8px;
    }
    .task-tabs {
      gap: 0;
    }
    .task-tabs button {
      padding-inline: 6px;
      gap: 4px;
    }
    .session-panel {
      flex-wrap: wrap;
    }
    .session-panel :deep(.ant-select) {
      flex-basis: 100%;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .task-tabs button,
    .empty-shortcuts button {
      transition: none;
    }
  }
</style>
