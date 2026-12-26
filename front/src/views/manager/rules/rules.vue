<template>
  <div :inert="saving || undefined">
    <a-space v-if="manifest.settings?.length" wrap class="settings">
      <label
        v-for="field in manifest.settings"
        :key="field.key"
        class="setting"
        :for="`setting-${field.key}`"
      >
        {{ settingLabel(field) }}
        <a-input-number
          :id="`setting-${field.key}`"
          :min="field.min"
          :max="field.max"
          :precision="0"
          v-model:value="values[field.key]"
        />
      </label>
    </a-space>
    <ManifestEditor
      ref="editor"
      :manifest="manifest"
      :system-default="isDefault"
      :changed="changed"
      v-model="rules"
    />
  </div>
  <footer ref="bar" tabindex="-1" class="save-bar">
    <a-alert v-if="issue" :message="issue.message" type="warning" show-icon>
      <template v-if="issue.id" #action
        ><a-button type="link" size="small" @click="locateIssue">{{
          t('ruleLocate')
        }}</a-button></template
      >
    </a-alert>
    <div class="save-actions" :class="{ clean: !dirty }">
      <div class="context">
        <strong :title="desc || record?.desc">{{
          desc || record?.desc
        }}</strong>
        <span v-if="!isAdd">{{ t('ruleImpact', { count: references }) }}</span>
      </div>
      <a-button
        v-if="changes.length"
        ref="reviewButton"
        data-testid="review"
        :disabled="saving"
        @click="reviewOpen = true"
        >{{ t('ruleReview', { count: changes.length }) }}</a-button
      >
      <a-button
        type="primary"
        :loading="saving"
        :disabled="!dirty || !!issue"
        @click="onSave"
        >{{ t('common.save') }}</a-button
      >
    </div>
  </footer>
  <a-drawer
    v-model:open="reviewOpen"
    @after-open-change="returnToBar"
    :title="t('ruleReview', { count: changes.length })"
    width="min(560px, 100vw)"
  >
    <p v-if="!isAdd">{{ t('ruleImpact', { count: references }) }}</p>
    <section v-for="change in changes" :key="change.key" class="change">
      <div class="change-title">
        <strong>{{ change.title }}</strong>
        <a-button
          type="link"
          size="small"
          :aria-label="`${t('ruleUndo')} ${change.title}`"
          @click="undo(change)"
          ><template #icon><UndoOutlined /></template
          >{{ t('ruleUndo') }}</a-button
        >
      </div>
      <div v-for="field in change.fields" :key="field.label" class="comparison">
        <span>{{ field.label }}</span>
        <div
          ><span>{{ t('ruleBefore') }}</span> {{ field.before || '—' }}</div
        >
        <div
          ><span>{{ t('ruleAfter') }}</span> {{ field.after || '—' }}</div
        >
      </div>
    </section>
  </a-drawer>
  <a-drawer
    v-model:open="historyOpen"
    :title="$t('ruleHistory')"
    placement="right"
    width="min(620px, 100vw)"
  >
    <a-alert
      v-if="dirty"
      show-icon
      type="info"
      :message="t('ruleFinishFirst')"
    />
    <a-table
      bordered
      size="small"
      :scroll="{ x: 520 }"
      row-key="id"
      :columns="historyCol"
      :data-source="history"
      :pagination="{ pageSize: 10, hideOnSinglePage: true }"
    >
      <template #bodyCell="{ column, record: entry }">
        <template v-if="column.dataIndex === 'action'">
          <a-popconfirm
            v-if="entry.can_rollback && !dirty"
            :title="$t('ruleRollbackConfirm')"
            @confirm="onRollback(entry)"
          >
            <a-button size="small" danger>{{ $t('ruleRollback') }}</a-button>
          </a-popconfirm>
          <span v-else>{{ t('ruleNoRollback') }}</span>
        </template>
      </template>
    </a-table>
  </a-drawer>
</template>
<script lang="ts" setup>
  import { computed, ref, shallowRef } from 'vue';
  import { App } from 'ant-design-vue';
  import { useI18n } from 'vue-i18n';
  import {
    type RuleSet,
    type RuleHistory,
    type RuleSetting,
    type RuleManifest,
    type RuleSetRule,
    addRules,
    updateRules,
    getRuleHistory,
    rollbackRule,
  } from '@/apis/rules';
  import { UndoOutlined } from '@ant-design/icons-vue';
  import { initialRule, manifestIssue, sameRule } from './manifest';
  import ManifestEditor from './ManifestEditor.vue';

  const props = defineProps<{
    manifest: RuleManifest;
    record?: RuleSet;
    desc: string;
    isAdd?: boolean;
  }>();
  const emit = defineEmits<{
    'ok': [id: number];
    'update:desc': [value: string];
    'name-required': [];
  }>();
  const { t, te } = useI18n();
  const { message } = App.useApp();
  const editor = ref<InstanceType<typeof ManifestEditor>>();
  const isDefault = computed(
    () => !props.isAdd && props.record?.default_key === props.manifest.dialect,
  );
  // 列表和工作副本隔离；ManifestEditor 始终以不可变方式替换已改动项。
  const rules = shallowRef<RuleSetRule[]>(props.record?.definition.rules ?? []);
  const settingLabel = (field: RuleSetting) =>
    field.i18n && te(field.i18n) ? t(field.i18n) : field.name;
  const values = ref<Record<string, number | null>>({});
  for (const field of props.manifest.settings ?? []) {
    const value = props.record?.definition.settings[field.key];
    values.value[field.key] = typeof value === 'number' ? value : field.min;
  }
  const originalValues = { ...values.value };
  const settingsProblem = computed(() => {
    for (const field of props.manifest.settings ?? []) {
      const value = values.value[field.key];
      if (
        value == null ||
        !Number.isSafeInteger(value) ||
        value < field.min ||
        value > field.max
      )
        return {
          id: field.key,
          message: t('ruleSettingInvalid', {
            name: settingLabel(field),
            min: field.min,
            max: field.max,
          }),
        };
    }
    return undefined;
  });
  const references = computed(
    () => props.record?.ref_count ?? props.record?.ref_sources?.length ?? 0,
  );
  const saving = ref(false);
  const reviewOpen = ref(false);
  const bar = ref<HTMLElement>();
  const reviewButton = ref<{ $el: HTMLButtonElement }>();
  function returnToBar(open: boolean) {
    if (!open)
      (reviewButton.value?.$el ?? bar.value)?.focus({ preventScroll: true });
  }
  const original = new Map(
    props.record?.definition.rules.map((item) => [item.id, item]),
  );
  const catalog = new Map(props.manifest.rules.map((meta) => [meta.id, meta]));
  const changed = computed(
    () =>
      new Set(
        rules.value
          .filter((rule) => {
            const meta = catalog.get(rule.id);
            return (
              !meta ||
              !sameRule(rule, original.get(rule.id) ?? initialRule(meta))
            );
          })
          .map((rule) => rule.id),
      ),
  );
  const issue = computed(
    () =>
      settingsProblem.value ??
      manifestIssue(props.manifest, rules.value, isDefault.value),
  );
  function locateIssue() {
    const id = issue.value?.id;
    if (!id) return;
    if (settingsProblem.value) {
      const input = document.getElementById(`setting-${id}`);
      input?.focus();
      input?.scrollIntoView?.({ block: 'center' });
    } else void editor.value?.locate(id);
  }
  type Change = {
    key: string;
    title: string;
    fields: { label: string; before: string; after: string }[];
    restore: () => void;
  };
  const changes = computed(() => {
    const items: Change[] = [];
    const oldName = props.record?.desc ?? '';
    if (
      !props.isAdd &&
      !isDefault.value &&
      props.desc.trim() !== oldName.trim()
    ) {
      items.push({
        key: 'name',
        title: t('rulePolicyName'),
        fields: [{ label: '', before: oldName, after: props.desc.trim() }],
        restore: () => emit('update:desc', oldName),
      });
    }
    for (const field of props.manifest.settings ?? []) {
      const key = field.key;
      if (values.value[key] !== originalValues[key])
        items.push({
          key: `setting:${key}`,
          title: settingLabel(field),
          fields: [
            {
              label: '',
              before: String(originalValues[key]),
              after: String(values.value[key] ?? ''),
            },
          ],
          restore: () => {
            values.value[key] = originalValues[key];
          },
        });
    }
    const levels = {
      error: t('ruleLevelError'),
      warn: t('ruleLevelWarn'),
      observe: t('ruleLevelObserve'),
    };
    for (const rule of rules.value) {
      const meta = catalog.get(rule.id);
      if (!meta || !changed.value.has(rule.id)) continue;
      const saved = original.get(rule.id);
      const base = saved ?? initialRule(meta);
      const fields: Change['fields'] = [];
      const diff = (label: string, before: unknown, after: unknown) => {
        if (before !== after)
          fields.push({
            label,
            before: String(before ?? ''),
            after: String(after ?? ''),
          });
      };
      diff(
        meta.effect && te(`manifestEffect.${meta.effect}`)
          ? t(`manifestEffect.${meta.effect}`)
          : t('customRuleEnabled'),
        t(base.enabled ? 'ruleOn' : 'ruleOff'),
        t(rule.enabled ? 'ruleOn' : 'ruleOff'),
      );
      diff(t('ruleLevelTitle'), levels[base.level], levels[rule.level]);
      if (meta.param_key)
        diff(
          meta.param_key,
          base.params?.[meta.param_key],
          rule.params?.[meta.param_key],
        );
      items.push({
        key: `rule:${rule.id}`,
        title: te(rule.id + '.name') ? t(rule.id + '.name') : meta.name,
        fields,
        restore: () => {
          rules.value = saved
            ? rules.value.map((item) => (item.id === rule.id ? saved : item))
            : rules.value.filter((item) => item.id !== rule.id);
        },
      });
    }
    return items;
  });
  const dirty = computed(() => !!props.isAdd || changes.value.length > 0);
  function undo(change: Change) {
    if (changes.value.length === 1) reviewOpen.value = false;
    change.restore();
  }
  async function onSave() {
    if (saving.value || !editor.value || issue.value || !dirty.value) return;
    const { record, manifest, isAdd } = props;
    const desc = isDefault.value ? record!.desc : props.desc.trim();
    if (!desc) {
      message.warning(t('manifestNameRequired'));
      emit('name-required');
      return;
    }
    const target = { dialect: manifest.dialect, scope: 'data_source' } as const;
    const settings = { ...record?.definition.settings };
    for (const [key, value] of Object.entries(values.value))
      if (value != null) settings[key] = value;
    const policy = {
      ...target,
      desc,
      definition: { ...target, settings, rules: rules.value },
    };
    saving.value = true;
    try {
      if (isAdd) {
        const { data } = await addRules(policy);
        if (data.code === 1200) {
          message.success(t('ruleSetCreated'));
          emit('ok', data.payload.id);
        }
      } else if (record) {
        const { data } = await updateRules({
          ...policy,
          id: record.id,
          version: record.version,
        });
        if (data.code === 1200) {
          message.success(t('ruleSaved'));
          emit('ok', record.id);
        }
      }
    } finally {
      saving.value = false;
    }
  }
  const historyOpen = ref(false);

  const history = ref<RuleHistory[]>([]);

  const historyCol = [
    { title: t('ruleCreatedAt'), dataIndex: 'created_at', width: 150 },
    { title: t('ruleOperator'), dataIndex: 'operator', width: 110 },
    { title: t('common.desc'), dataIndex: 'note' },
    { title: t('common.action'), dataIndex: 'action', width: 90 },
  ];

  const historyLoading = ref(false);
  const onHistory = async () => {
    if (!props.record || props.isAdd || saving.value || historyLoading.value)
      return;
    historyLoading.value = true;
    try {
      const { data } = await getRuleHistory(props.record.id);
      if (data.code !== 1200 || props.isAdd || saving.value) return;
      history.value = data.payload;
      historyOpen.value = true;
    } finally {
      historyLoading.value = false;
    }
  };

  const onRollback = async (entry: RuleHistory) => {
    if (
      !props.record ||
      props.isAdd ||
      dirty.value ||
      saving.value ||
      !entry.can_rollback ||
      entry.rule_id !== props.record.id
    )
      return;
    saving.value = true;
    try {
      const { data } = await rollbackRule({
        id: entry.id,
        version: props.record.version,
      });
      if (data.code !== 1200) return;
      emit('ok', props.record.id);
      message.success(t('ruleRollbackDone'));
      historyOpen.value = false;
    } finally {
      saving.value = false;
    }
  };
  defineExpose({ dirty, saving, historyLoading, onHistory });
</script>
<style scoped>
  .settings {
    margin-bottom: 12px;
  }
  .setting {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .save-bar {
    position: sticky;
    bottom: 0;
    z-index: 5;
    background: var(--ui-surface);
    border-top: 1px solid var(--ui-border);
    padding: 12px 0 max(12px, env(safe-area-inset-bottom));
  }
  .save-bar :deep(.ant-alert) {
    margin-bottom: 10px;
    overflow-wrap: anywhere;
    max-height: 25vh;
    overflow: auto;
  }
  .save-actions,
  .context,
  .change-title {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .context {
    min-width: 0;
    flex: 1;
    color: var(--ui-text-muted);
  }
  .context strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ui-text);
  }
  .context span {
    flex-shrink: 0;
    font-size: 13px;
  }
  .change {
    padding: 14px 0;
    border-top: 1px solid var(--ui-border);
    overflow-wrap: anywhere;
  }
  .change-title {
    justify-content: space-between;
  }
  .comparison {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 4px 16px;
    padding-top: 8px;
    white-space: pre-wrap;
  }
  .comparison > span {
    grid-column: 1/-1;
  }
  .comparison > span:empty {
    display: none;
  }
  .comparison div span {
    font-size: 13px;
    color: var(--ui-text-muted);
  }
  .comparison div:last-child {
    color: var(--ui-focus);
  }
  @container (max-width:620px) {
    .save-actions {
      gap: 8px;
      flex-wrap: wrap;
      justify-content: flex-end;
    }
    .context {
      flex-basis: 100%;
      justify-content: space-between;
    }
    .clean .context {
      flex: 1;
    }
    .clean .context strong {
      display: none;
    }
    .context span {
      flex-shrink: 1;
      overflow-wrap: anywhere;
    }
    .setting {
      flex-wrap: wrap;
      gap: 6px;
    }
  }
  @media (max-width: 480px) {
    .comparison {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
