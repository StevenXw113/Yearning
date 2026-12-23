<template>
  <div class="page-toolbar">
    <div class="page-toolbar-search">
      <a-input-search
        :placeholder="$t('ruleSearchTips')"
        enter-button
        style="max-width: 320px"
        @search="onSearch"
      />
    </div>
    <a-space wrap>
      <a-button @click="helpOpen = true">{{ $t('ruleHelp') }}</a-button>
      <a-button v-if="!isAdd" @click="onHistory">{{
        $t('ruleHistory')
      }}</a-button>
      <a-button type="primary" @click="onSave">{{
        $t('common.save')
      }}</a-button>
    </a-space>
  </div>
  <a-segmented
    class="rule-categories"
    v-model:value="activeCat"
    :options="catOptions"
  />
  <a-table
    bordered
    :columns="col"
    :scroll="{ x: 1000 }"
    :data-source="rules"
    :pagination="{
      pageSize: props.engine === 'hbase' ? 30 : 20,
      showTotal: (total: number) => $t('common.count', { count: total }),
    }"
    size="small"
  >
    <template #bodyCell="{ column, record }">
      <template v-if="column.dataIndex === 'name'">
        <div>{{ record.displayName }}</div>
        <code class="rule-id">{{ record.name }}</code>
      </template>
      <template v-if="column.dataIndex === 'level'">
        <span v-if="record.fixedLevel" :aria-label="record.fixedLevel">—</span>
        <span v-else-if="isDBAApprovalRule(record)">{{
          $t('ruleDBAApprovalLevel')
        }}</span>
        <a-select
          v-else
          size="small"
          style="width: 100%"
          :value="
            ruleConfig(ruleValues, record.name, false).RuleLevel?.[
              record.name
            ] || ''
          "
          :aria-label="`${record.displayName} ${t('ruleLevelTitle')}`"
          :options="levelOptions(record)"
          @change="(v: string) => setLevel(record.name, v)"
        />
      </template>
      <template v-if="column.dataIndex === 'action'">
        <a-space v-if="record.tp === 0" wrap>
          <a-switch
            :aria-label="record.displayName"
            :checked="isRuleEnabled(record)"
            :disabled="isDBAApprovalRule(record)"
            @update:checked="(v: boolean) => setEngineValue(record, v)"
          ></a-switch>
        </a-space>
        <a-input-number
          v-if="record.tp === 1"
          :min="record.minValue ?? 0"
          :max="record.maxValue ?? Number.MAX_SAFE_INTEGER"
          :precision="0"
          :aria-label="record.displayName"
          :value="ruleConfig(ruleValues, record.name, false)[record.name]"
          @update:value="
            (v: string | number | null) => setEngineValue(record, v)
          "
        >
        </a-input-number>
        <a-input
          v-if="record.tp === 2"
          :value="ruleConfig(ruleValues, record.name, false)[record.name]"
          @update:value="
            (v: string | number | null) => setEngineValue(record, v)
          "
        ></a-input>
        <a-textarea
          v-if="record.tp === 3"
          :value="ruleConfig(ruleValues, record.name, false)[record.name]"
          @update:value="
            (v: string | number | null) => setEngineValue(record, v)
          "
          :rows="6"
        >
        </a-textarea>
      </template>
    </template>
  </a-table>

  <a-modal
    v-model:open="helpOpen"
    :title="$t('ruleHelp')"
    :footer="null"
    :width="680"
  >
    <p>{{ $t('ruleHelpIntro') }}</p>
    <p>{{ $t('ruleDBAApprovalPolicyDesc') }}</p>
    <ul style="padding-left: 18px">
      <li>{{ $t('ruleHelpAdd') }}</li>
      <li>{{ $t('ruleHelpEnable') }}</li>
      <li>{{ $t('ruleHelpDelete') }}</li>
    </ul>
    <p style="margin-bottom: 0">{{ $t('ruleHelpDoc') }}</p>
  </a-modal>

  <a-drawer
    v-model:open="historyOpen"
    :title="$t('ruleHistory')"
    placement="right"
    :width="560"
  >
    <a-table
      bordered
      size="small"
      :columns="historyCol"
      :data-source="history"
      :pagination="{ pageSize: 10 }"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.dataIndex === 'action'">
          <a-popconfirm
            :title="$t('ruleRollbackConfirm')"
            @confirm="onRollback(record.id)"
          >
            <a-button size="small" danger>{{ $t('ruleRollback') }}</a-button>
          </a-popconfirm>
        </template>
      </template>
    </a-table>
  </a-drawer>

  <a-back-top />
</template>

<script lang="ts" setup>
  import {
    Rule,
    rule,
    ruleCategories,
    filterRules,
    filterByEngine,
    categoryCounts,
    ruleConfig,
    type RuleCategory,
    type RuleEngine,
  } from './rules';
  import { computed, onMounted, ref, watch } from 'vue';
  import {
    Rules,
    RuleHistory,
    getRulesList,
    updateRules,
    updateGlobalRules,
    addRules,
    getRuleHistory,
    rollbackRule,
    buildMongoRuleSetDefinition,
    updateMongoRuleSetDefinition,
    type RuleSetDefinition,
  } from '@/apis/rules';
  import { App } from 'ant-design-vue';
  const { message } = App.useApp();
  import { useI18n } from 'vue-i18n';

  const props = defineProps<{
    global?: boolean;
    desc: string;
    isAdd?: boolean;
    // 只显示该数据库类型适用的规则；不传 = 全部（开关仍是同一份全局配置）
    engine?: RuleEngine;
  }>();

  const { t } = useI18n();

  const emit = defineEmits(['ok']);

  const col = computed(() =>
    [
      {
        title: t('common.table.name'),
        dataIndex: 'name',
        width: 220,
      },
      {
        title: t('common.table.type'),
        dataIndex: 'type',
        width: 80,
        filters: [
          { text: 'DDL', value: 'DDL' },
          { text: 'DML', value: 'DML' },
          { text: 'MongoDB', value: 'MongoDB' },
          { text: 'Redis', value: 'Redis' },
          { text: 'HBase', value: 'HBase' },
          { text: 'Doris', value: 'Doris' },
          { text: 'PostgreSQL', value: 'PostgreSQL' },
        ],
        onFilter: (value: string, record: any) => record.type.includes(value),
      },
      {
        title: t('common.desc'),
        dataIndex: 'desc',
      },
      {
        // 规则级别：拦截(错误) / 提示(警告) / 观察。后两者不拦提交，用于新规则灰度上线。
        title: t('ruleLevelTitle'),
        dataIndex: 'level',
        width: 130,
      },
      {
        title: t('common.action'),
        dataIndex: 'action',
        width: 180,
      },
    ].filter(
      (column) =>
        column.dataIndex !== 'type' ||
        new Set(pool.value.map((r) => r.type)).size > 1,
    ),
  );

  // 未配置时显示「默认(拦截)」这种直白写法：括号里是这条规则自带的默认级别
  // （rules.ts 的 level，由 archguard 核对与引擎 DefaultLevel 一致；SQL 规则缺省一律 error）。
  const shortLevel = (v?: string) => {
    switch (v) {
      case 'warn':
        return t('ruleLevelShortWarn');
      case 'observe':
        return t('ruleLevelShortObserve');
      default:
        return t('ruleLevelShortError');
    }
  };

  const levelOptions = (r: Rule) => [
    { value: '', label: `${t('ruleLevelDefault')}(${shortLevel(r.level)})` },
    { value: 'error', label: t('ruleLevelError') },
    { value: 'warn', label: t('ruleLevelWarn') },
    { value: 'observe', label: t('ruleLevelObserve') },
  ];

  // 开关仍按引擎命名空间存放；DBA 策略由后端强制，页面只展示固定状态。
  const ruleValues = ref<Rules>({});
  const currentDefinition = ref<RuleSetDefinition | null>(null);

  const isMongoRuleSet = computed(() => props.engine === 'mongo');

  const isDBAApprovalRule = (r: Rule) => Boolean(r.dbaApproval);

  const isRuleEnabled = (r: Rule) => {
    if (isDBAApprovalRule(r)) return true;
    const config = ruleConfig(ruleValues.value, r.name, false);
    return r.catalogRule
      ? config.RuleEnabled?.[r.name] === true
      : Boolean(config[r.name]);
  };

  const setEngineValue = (r: Rule, v: boolean | string | number | null) => {
    if (v === null) v = 0;
    if (isDBAApprovalRule(r)) return;
    if (r.catalogRule) {
      (ruleConfig(ruleValues.value, r.name).RuleEnabled ??= {})[r.name] =
        v === true;
      return;
    }
    ruleConfig(ruleValues.value, r.name)[r.name] = v;
  };

  // 列表 = 分类页签 × 搜索关键字 的交集;rule 是静态名单,过滤全部走计算属性
  const activeCat = ref<RuleCategory | 'all'>('all');
  const keyword = ref('');
  // 按数据库类型过滤后的规则池：分类页签的计数也要基于它，否则数字与实际行数对不上
  const pool = computed(() =>
    filterByEngine(rule, props.engine).filter(
      (r) => props.global || props.engine === 'hbase' || r.type !== 'HBase',
    ),
  );
  const counts = computed(() => categoryCounts(pool.value, props.engine));
  const catOptions = computed(() => [
    {
      label: `${t('ruleCatAll')} (${counts.value.all})`,
      value: 'all' as const,
    },
    ...ruleCategories(props.engine)
      .filter((c) => counts.value[c.key] > 0)
      .map((c) => ({
        label: `${t(c.i18n)} (${counts.value[c.key]})`,
        value: c.key,
      })),
  ]);
  const rules = computed(() =>
    filterRules(pool.value, activeCat.value, props.engine).filter(
      (item) =>
        keyword.value === '' ||
        [item.name, item.displayName, item.desc].some((value) =>
          value?.toLowerCase().includes(keyword.value.toLowerCase()),
        ),
    ),
  );

  watch(
    () => props.engine,
    () => {
      activeCat.value = 'all';
      keyword.value = '';
      if (props.isAdd) ruleValues.value = {};
    },
  );

  const id = ref(0);

  const onSearch = (vl: string) => {
    keyword.value = vl;
  };

  const applyRules = (r: Rules) => {
    ruleValues.value = r;
    if (isMongoRuleSet.value) {
      // DBA 硬底线规则在 UI 与 Definition 中都不可关闭。
      for (const name of [
        'MongoForbidDropCollection',
        'MongoForbidAdminCommand',
      ]) {
        ruleConfig(ruleValues.value, name)[name] = true;
      }
    }
  };

  // 全局规则自己拉数据（类型页签切换会重建组件，父级注入会丢）；规则集仍由父级 onRules 注入
  onMounted(async () => {
    if (!props.global) return;
    const { data } = await getRulesList();
    applyRules(data.payload as unknown as Rules);
  });

  // 级别下拉：未配置就是「默认」——引擎按规则自带的默认级别处理
  // （安全类 error、结构与性能类 warn）。这里必须把键删掉而不是写空串，
  // 否则页面会把「没人配过」显示成「配了某个值」。
  const setLevel = (name: string, v: string) => {
    const target = rule.find((item) => item.name === name);
    if (target?.dbaApproval) return;
    const levels = (ruleConfig(ruleValues.value, name).RuleLevel ??= {});
    if (v === '') {
      delete levels[name];
      return;
    }
    levels[name] = v;
  };

  const onRules = (
    r: Rules,
    ids: number,
    definition?: RuleSetDefinition | null,
  ) => {
    applyRules(r);
    id.value = ids;
    // Definition 是引擎事实来源；编辑时带着它保存，避免丢掉 UI 未映射的规则。
    currentDefinition.value = definition ?? null;
  };

  // Definition 生成器按扁平的 Mongo* 字段读取；audit_role 仍保留命名空间结构。
  const mongoDefinitionAudit = (audit: Rules): Rules => {
    const nested = (audit.mongodb ?? {}) as Record<string, unknown>;
    const flat = { ...audit, ...nested } as Rules;
    flat.RuleLevel = {
      ...(audit.RuleLevel ?? {}),
      ...((nested.RuleLevel as Record<string, string> | undefined) ?? {}),
    };
    return flat;
  };

  const onSave = async () => {
    const audit: Rules =
      !props.global && props.engine === 'hbase'
        ? { hbase: ruleValues.value.hbase ?? {} }
        : ruleValues.value;
    const definitionAudit = mongoDefinitionAudit(audit);
    if (props.isAdd) {
      const { data } = await addRules({
        desc: props.desc,
        audit_role: audit,
        ...(props.engine === 'postgres' || props.engine === 'hbase'
          ? { dialect: props.engine, scope: 'data_source' }
          : {}),
        ...(isMongoRuleSet.value
          ? {
              definition: buildMongoRuleSetDefinition(definitionAudit),
              dialect: 'mongodb',
              scope: 'data_source',
            }
          : {}),
      });
      if (data.code !== 1200) return;
    } else if (props.global) {
      const { data } = await updateGlobalRules(audit);
      if (data.code !== 1200) return;
    } else if (isMongoRuleSet.value) {
      const { data } = await updateRules({
        desc: props.desc,
        audit_role: audit,
        definition: updateMongoRuleSetDefinition(
          currentDefinition.value,
          definitionAudit,
        ),
        dialect: 'mongodb',
        scope: 'data_source',
        id: id.value,
      });
      if (data.code !== 1200) return;
    } else {
      const { data } = await updateRules({
        desc: props.desc,
        audit_role: audit,
        ...(props.engine === 'postgres' || props.engine === 'hbase'
          ? { dialect: props.engine, scope: 'data_source' }
          : {}),
        id: id.value,
      });
      if (data.code !== 1200) return;
    }
    emit('ok');
  };

  // 全局规则的历史挂在 rule_id=0 上，规则集历史挂在各自的 id 上（与后端一致）。
  const ruleId = computed(() => (props.global ? 0 : id.value));

  const historyOpen = ref(false);

  const helpOpen = ref(false);

  const history = ref<RuleHistory[]>([]);

  const historyCol = [
    { title: t('ruleCreatedAt'), dataIndex: 'created_at', width: 150 },
    { title: t('ruleOperator'), dataIndex: 'operator', width: 110 },
    { title: t('common.desc'), dataIndex: 'note' },
    { title: t('common.action'), dataIndex: 'action', width: 90 },
  ];

  const onHistory = async () => {
    const { data } = await getRuleHistory(ruleId.value);
    if (data.code !== 1200) return;
    history.value = data.payload;
    historyOpen.value = true;
  };

  const onRollback = async (hid: number) => {
    const { data } = await rollbackRule(hid);
    if (data.code !== 1200) return;
    currentDefinition.value = data.payload.definition || null;
    applyRules(data.payload.audit_role);
    message.success(t('ruleRollbackDone'));
    historyOpen.value = false;
  };

  defineExpose({
    onRules,
  });
</script>

<style scoped>
  .rule-id {
    color: var(--ant-color-text-secondary, #737373);
    font-size: 12px;
    overflow-wrap: anywhere;
  }

  .rule-categories {
    max-width: 100%;
    margin-bottom: 16px;
  }

  .rule-categories :deep(.ant-segmented-group) {
    flex-wrap: wrap;
  }
</style>
