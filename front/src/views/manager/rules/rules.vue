<template>
  <a-row>
    <a-col :span="14">
      <a-input-search
        :placeholder="$t('ruleSearchTips')"
        enter-button
        style="max-width: 320px"
        @search="onSearch"
      />
    </a-col>
    <a-col :span="9" offset="1" style="text-align: right">
      <a-button style="margin-right: 8px" @click="helpOpen = true">{{
        $t('ruleHelp')
      }}</a-button>
      <a-button v-if="!isAdd" style="margin-right: 8px" @click="onHistory">{{
        $t('ruleHistory')
      }}</a-button>
      <a-button
        v-if="global"
        style="margin-right: 8px"
        @click="onCheckUpstream"
        >{{ $t('upstreamCheck') }}</a-button
      >
      <a-button type="primary" @click="onSave">{{
        $t('common.save')
      }}</a-button>
    </a-col>
  </a-row>
  <br />
  <a-segmented v-model:value="activeCat" :options="catOptions" />
  <br />
  <a-table
    bordered
    :columns="col"
    :data-source="rules"
    :pagination="{
      pageSize: 20,
      showTotal: (total: number) => $t('common.count', { count: total }),
    }"
    size="small"
  >
    <template #bodyCell="{ column, record }">
      <template v-if="column.dataIndex === 'name'">
        <div>{{ record.name }}</div>
        <a-space v-if="record.ids || record.settingKey" wrap size="small">
          <a-tag v-for="id in record.ids || []" :key="id" color="blue">
            {{ id }}
          </a-tag>
          <a-tag v-if="record.settingKey" :key="record.settingKey" color="cyan">
            {{ record.settingKey }}
          </a-tag>
          <a-tag v-if="record.dbaApproval" :key="'dba'" color="red">DBA</a-tag>
        </a-space>
      </template>
      <template v-if="column.dataIndex === 'level'">
        <a-select
          size="small"
          style="width: 100%"
          :value="
            ruleConfig(engine, record.name).RuleLevel?.[record.name] || ''
          "
          :options="levelOptions(record)"
          @change="(v: string) => setLevel(record.name, v)"
        />
      </template>
      <template v-if="column.dataIndex === 'action'">
        <a-switch
          v-if="record.tp === 0"
          :checked="
            isDBAApprovalRule(record)
              ? true
              : Boolean(ruleConfig(engine, record.name)[record.name])
          "
          :disabled="isDBAApprovalRule(record)"
          @update:checked="(v: boolean) => setEngineValue(record, v)"
        ></a-switch>
        <a-input-number
          v-if="record.tp === 1"
          v-model:value="ruleConfig(engine, record.name)[record.name]"
        >
        </a-input-number>
        <a-input
          v-if="record.tp === 2"
          v-model:value="ruleConfig(engine, record.name)[record.name]"
        ></a-input>
        <a-textarea
          v-if="record.tp === 3"
          v-model:value="ruleConfig(engine, record.name)[record.name]"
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
    RULE_CATEGORIES,
    filterRules,
    filterByEngine,
    categoryCounts,
    ruleConfig,
    withRuleVersions,
    type RuleCategory,
    type RuleEngine,
  } from './rules';
  import { computed, onMounted, ref } from 'vue';
  import {
    Rules,
    RuleHistory,
    getRulesList,
    updateRules,
    updateGlobalRules,
    addRules,
    checkUpstreamRules,
    getRuleHistory,
    rollbackRule,
    buildMongoRuleSetDefinition,
    updateMongoRuleSetDefinition,
    type RuleSetDefinition,
  } from '@/apis/rules';
  import { App } from 'ant-design-vue';
  const { message, modal } = App.useApp();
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

  const col = [
    {
      title: t('common.table.name'),
      dataIndex: 'name',
      width: 50,
    },
    {
      title: t('common.table.type'),
      dataIndex: 'type',
      width: 80,
      filters: [
        { text: 'DDL', value: 'DDL' },
        { text: 'DML', value: 'DML' },
        { text: 'Online-DDL', value: 'Online-DDL' },
        { text: 'MongoDB', value: 'Mongo' },
        { text: 'Redis', value: 'Redis' },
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
      width: 300,
    },
  ];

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

  // 规则开关仍按引擎命名空间存放（MongoDB/Redis 的新架构），DBA 硬底线只在 UI 上锁死。
  const engine = ref<Rules>(withRuleVersions());
  const currentDefinition = ref<RuleSetDefinition | null>(null);

  const isMongoRuleSet = computed(() => props.engine === 'mongo');

  const isDBAApprovalRule = (r: Rule) => Boolean(r.dbaApproval);

  const setEngineValue = (r: Rule, v: boolean) => {
    if (isDBAApprovalRule(r)) return;
    ruleConfig(engine.value, r.name)[r.name] = v;
  };

  // 列表 = 分类页签 × 搜索关键字 的交集;rule 是静态名单,过滤全部走计算属性
  const activeCat = ref<RuleCategory | 'all'>('all');
  const keyword = ref('');
  // 按数据库类型过滤后的规则池：分类页签的计数也要基于它，否则数字与实际行数对不上
  const pool = computed(() => filterByEngine(rule, props.engine));
  const counts = computed(() => categoryCounts(pool.value));
  const catOptions = computed(() => [
    {
      label: `${t('ruleCatAll')} (${counts.value.all})`,
      value: 'all' as const,
    },
    ...RULE_CATEGORIES.map((c) => ({
      label: `${t(c.i18n)} (${counts.value[c.key]})`,
      value: c.key,
    })),
  ]);
  const rules = computed(() =>
    filterRules(pool.value, activeCat.value).filter(
      (item) => keyword.value === '' || item.desc.indexOf(keyword.value) !== -1,
    ),
  );

  const id = ref(0);

  const onSearch = (vl: string) => {
    keyword.value = vl;
  };

  const applyRules = (r: Rules) => {
    engine.value = r;
    if (isMongoRuleSet.value) {
      // DBA 硬底线规则在 UI 与 v2 Definition 中都不可关闭。
      for (const name of [
        'MongoForbidDropCollection',
        'MongoForbidAdminCommand',
      ]) {
        ruleConfig(engine.value, name)[name] = true;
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
    const levels = (ruleConfig(engine.value, name).RuleLevel ??= {});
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
    // v2 Definition 是引擎事实来源；编辑时带着它保存，避免丢掉 UI 未映射的规则。
    currentDefinition.value = definition ?? null;
  };

  // Definition 生成器按旧的扁平 Mongo* 字段读取；audit_role 仍保留命名空间结构。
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
    const audit = withRuleVersions(engine.value);
    const definitionAudit = mongoDefinitionAudit(audit);
    if (props.isAdd) {
      await addRules({
        desc: props.desc,
        audit_role: audit,
        ...(isMongoRuleSet.value
          ? {
              definition: buildMongoRuleSetDefinition(definitionAudit),
              dialect: 'mongodb',
              scope: 'data_source',
            }
          : {}),
      });
    } else if (props.global) {
      await updateGlobalRules(audit);
    } else if (isMongoRuleSet.value) {
      await updateRules({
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
    } else {
      await updateRules({
        desc: props.desc,
        audit_role: audit,
        id: id.value,
      });
    }
    emit('ok');
  };

  // 只检测：上游规则随引擎编译，页面不会自动更新任何文件。
  const onCheckUpstream = async () => {
    const { data } = await checkUpstreamRules();
    if (data.code !== 1200) return; // 非 1200 已由请求拦截器统一提示
    const { current, latest, hasUpdate, note } = data.payload;
    if (note) {
      message.warning(note);
      return;
    }
    if (hasUpdate) {
      modal.warning({
        title: t('upstreamNew'),
        content: t('upstreamNewDesc', { current, latest }),
      });
    } else {
      message.success(t('upstreamLatest', { version: current }));
    }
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
