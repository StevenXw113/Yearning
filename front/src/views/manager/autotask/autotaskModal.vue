<template>
  <a-modal
    v-if="draft"
    open
    :width="640"
    centered
    :title="t(editing ? 'auto.edit' : 'auto.create')"
    :ok-text="
      t(
        draft.status && !originalStatus
          ? 'auto.saveActive'
          : editing
            ? 'common.save'
            : 'common.create',
      )
    "
    :ok-button-props="{ disabled: !currentSource || !operations.length }"
    :mask-closable="false"
    :closable="!saving"
    :keyboard="!saving"
    :cancel-button-props="{ disabled: saving }"
    :confirm-loading="saving"
    @cancel="close"
    @ok="submit"
  >
    <div class="task-body" ref="body">
      <a-form
        ref="form"
        class="task-form"
        layout="vertical"
        :disabled="saving"
        :model="draft"
        :rules="rules"
        @finish="submit"
      >
        <a-form-item :label="t('auto.edit.name')" name="name" class="full"
          ><a-input
            v-model:value="draft.name"
            :maxlength="50"
            autocomplete="off"
        /></a-form-item>
        <a-form-item
          v-for="(field, index) in fields"
          :key="field"
          :label="label(field)"
          :name="field"
        >
          <a-select
            :value="draft[field] || undefined"
            :aria-label="label(field)"
            :placeholder="t('auto.pick', { field: label(field) })"
            :disabled="
              saving ||
              !loaded.has('idc') ||
              (index > 0 && !draft[fields[index - 1]]) ||
              (index > 1 && !currentSource)
            "
            :options="choices[field]"
            :loading="loading === field"
            show-search
            option-filter-prop="label"
            :not-found-content="
              loading === field
                ? null
                : t('auto.noOptions', { field: label(field) })
            "
            @dropdown-visible-change="$event && ensureLoaded(field)"
            @change="choose(field, String($event))"
          />
        </a-form-item>
        <a-form-item
          name="tp"
          :label="
            t(engine === 3 || engine === 2 ? 'auto.command' : 'auto.type')
          "
          :extra="typeHint"
        >
          <a-select
            v-model:value="draft.tp"
            :options="taskTypes"
            :disabled="saving || engine == null"
            :placeholder="
              t(engine == null ? 'auto.firstSource' : 'auto.chooseType')
            "
            option-filter-prop="label"
            show-search
            :list-height="320"
          />
        </a-form-item>
        <a-alert
          v-if="unavailable"
          class="full"
          type="warning"
          show-icon
          :message="t('auto.unavailable')"
        />
        <a-alert
          v-if="loadError"
          class="full"
          show-icon
          type="error"
          :message="t('auto.loadFailed', { field: label(loadError) })"
          ><template #action
            ><a-button size="small" @click="load(loadError)">{{
              t('common.retryLoad')
            }}</a-button></template
          ></a-alert
        >
        <a-form-item
          name="affect_rows"
          :label="t('auto.limit')"
          :extra="t('auto.limitHint')"
          ><a-input-number
            v-model:value="draft.affect_rows"
            :min="0"
            :max="2147483647"
            :step="1"
        /></a-form-item>
        <a-form-item :label="t('common.table.state')" name="status" class="full"
          ><div class="status"
            ><a-switch
              v-model:checked="draft.status"
              :checked-value="1"
              :un-checked-value="0"
              :aria-label="t('common.table.state')"
            />{{ t(draft.status ? 'auto.enabled' : 'auto.disabled') }}</div
          ></a-form-item
        >
        <a-alert
          v-if="draft.status"
          class="full"
          show-icon
          type="warning"
          :message="t('auto.enableHint') + ' ' + t('auto.scope')"
        />
        <a-alert
          v-if="saveError"
          class="full"
          show-icon
          type="error"
          :message="saveError"
        />
      </a-form>
    </div>
  </a-modal>
</template>
<script setup lang="ts">
  import { computed, nextTick, reactive, ref, watch } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { FormInstance } from 'ant-design-vue';
  import { antdFeedback } from '@/config/antdApp';
  import {
    type AutoTask,
    type SavedTask,
    type TaskOperation,
    type TaskSource,
    getTaskSources,
    operationGroups,
    updateAutoTask,
  } from '@/apis/autotask';
  import { querySchemaList, queryTableList } from '@/apis/source';
  const { t } = useI18n();
  const props = defineProps<{ operations: TaskOperation[] }>();
  const sources = ref<TaskSource[]>([]);
  const currentSource = computed(() =>
    sources.value.find(
      (s) =>
        s.source_id === draft.value?.source_id && s.idc === draft.value?.idc,
    ),
  );
  const engine = computed(() => currentSource.value?.db_type);
  const available = computed(() =>
    props.operations.filter(
      (op) => engine.value != null && op.engines.includes(engine.value),
    ),
  );
  const taskTypes = computed(() => operationGroups(available.value, t));
  const unavailable = computed(
    () =>
      draft.value?.source_id &&
      !loading.value &&
      !loadError.value &&
      (!currentSource.value ||
        (draft.value.tp != null &&
          !available.value.some((op) => op.value === draft.value?.tp))),
  );
  const typeHint = computed(() => {
    if (engine.value === 3) return t('auto.keyHint');
    if (engine.value === 2) return t('auto.mongoHint');
    const op = available.value.find((op) => op.value === draft.value?.tp);
    if (op?.label === 'UPSERT')
      return engine.value === 1
        ? 'ON CONFLICT … DO UPDATE'
        : 'ON DUPLICATE KEY UPDATE';
    return t('auto.sqlHint');
  });
  const emit = defineEmits<{ success: [created: boolean] }>();
  const form = ref<FormInstance>();
  const draft = ref<AutoTask>();
  const editing = computed(() => !!draft.value?.id);
  const originalStatus = ref(0);
  const saving = ref(false),
    saveError = ref('');
  const fields = ['idc', 'source_id', 'data_base', 'table'] as const;
  type Field = (typeof fields)[number];
  const keys = {
    idc: 'env',
    source_id: 'source',
    data_base: 'schema',
    table: 'table',
  };
  const label = (field: Field) => {
    if (field === 'table' && engine.value === 3) return t('auto.key');
    if (field === 'table' && engine.value === 2) return t('auto.collection');
    if (field === 'data_base' && engine.value === 1) return 'Schema';
    return t('common.table.' + keys[field]);
  };
  const rules = {
    tp: [
      {
        required: true,
        validator: (_: unknown, value: number) =>
          available.value.some((op) => op.value === value)
            ? Promise.resolve()
            : Promise.reject(new Error(t('auto.chooseType'))),
        message: t('auto.pick', { field: t('auto.type') }),
      },
    ],
    name: [
      { required: true, whitespace: true, message: t('common.check.name') },
    ],
    ...Object.fromEntries(
      fields.map((field) => [
        field,
        [{ required: true, message: t('common.check.' + keys[field]) }],
      ]),
    ),
    affect_rows: [
      {
        required: true,
        type: 'integer',
        min: 0,
        max: 2147483647,
        message: t('auto.limitInvalid'),
      },
    ],
  };
  type Choice = { value: string; label: string };
  const choices = reactive<Record<Field, Choice[]>>({
    idc: [],
    source_id: [],
    data_base: [],
    table: [],
  });
  const loaded = reactive(new Set<Field>());
  const loading = ref<Field>(),
    loadError = ref<Field>();
  const body = ref<HTMLDivElement>();
  watch(
    [() => draft.value?.status, saveError, loadError],
    ([status, error, failed], [previous]) => {
      if (!body.value) return;
      if (failed) {
        body.value
          .querySelector('.ant-alert-error')
          ?.scrollIntoView?.({ block: 'nearest' });
      } else if (error || (previous === 0 && status === 1)) {
        body.value.scrollTop = body.value.scrollHeight;
      }
    },
    { flush: 'post' },
  );
  let revision = 0;
  function open(task?: SavedTask) {
    originalStatus.value = task?.status ?? 0;
    draft.value = task
      ? { ...task }
      : {
          name: '',
          tp: undefined,
          idc: '',
          source_id: '',
          source: '',
          data_base: '',
          table: '',
          affect_rows: 0,
          status: 0,
        };
    saveError.value = '';
    sources.value = [];
    loaded.clear();
    for (const field of fields) {
      const value = task?.[field];
      choices[field] = value
        ? [{ value, label: field === 'source_id' ? task.source : value }]
        : [];
    }
    void load('idc');
  }
  function close() {
    if (saving.value) return;
    revision++;
    draft.value = undefined;
  }
  function sourceOptions(idc: string) {
    return sources.value
      .filter((s) => s.idc === idc)
      .map((s) => ({ value: s.source_id, label: s.source }));
  }
  function ensureLoaded(field: Field) {
    if (!loaded.has(field) && loading.value !== field) void load(field);
  }
  async function load(field: Field) {
    if (!draft.value) return;
    const id = ++revision;
    const { idc, source_id, data_base } = draft.value;
    loading.value = field;
    loadError.value = undefined;
    try {
      let options: Choice[];
      if (field === 'idc') {
        const { data } = await getTaskSources();
        if (id !== revision) return;
        if (data.code !== 1200 || !Array.isArray(data.payload))
          throw new Error('sources');
        sources.value = data.payload;
        options = [...new Set(sources.value.map((s) => s.idc))].map(
          (value) => ({ label: value, value }),
        );
        choices.source_id = sourceOptions(idc);
        loaded.add('source_id');
      } else if (field === 'source_id') {
        options = sourceOptions(idc);
      } else {
        const { data } = await (field === 'data_base'
          ? querySchemaList(source_id, undefined, 'local')
          : queryTableList(source_id, data_base, true));
        if (id !== revision) return;
        if (data.code !== 1200 || !Array.isArray(data.payload))
          throw new Error('options');
        options = data.payload.map((value) => ({ value, label: value }));
      }
      // 已保存的目标可能不再出现在本次目录中，保留原标签，不自动改选。
      const previous = choices[field].find(
        (item) => item.value === draft.value?.[field],
      );
      if (previous && !options.some((item) => item.value === previous.value))
        options.unshift(previous);
      choices[field] = options;
      loaded.add(field);
    } catch {
      if (id === revision) loadError.value = field;
    } finally {
      if (id === revision) loading.value = undefined;
    }
  }
  function choose(field: Field, value: string) {
    const task = draft.value;
    if (!task || task[field] === value) return;
    task[field] = value;
    if (field === 'idc' || field === 'source_id') {
      task.tp = undefined;
      void nextTick(() => form.value?.clearValidate('tp'));
    }
    if (field === 'idc') task.source = '';
    if (field === 'source_id')
      task.source =
        choices.source_id.find((item) => item.value === value)?.label || '';
    const children = fields.slice(fields.indexOf(field) + 1);
    for (const key of children) {
      task[key] = '';
      choices[key] = [];
      loaded.delete(key);
    }
    if (children.length) {
      void nextTick(() => form.value?.clearValidate(children));
      void load(children[0]);
    }
  }
  async function submit() {
    if (!draft.value || saving.value || !form.value) return;
    const task = draft.value;
    try {
      await form.value.validate();
    } catch {
      return;
    }
    if (saving.value || draft.value !== task) return;
    saving.value = true;
    saveError.value = '';
    try {
      const { data } = await updateAutoTask('curd', {
        ...task,
        source: currentSource.value?.source ?? task.source,
        name: task.name.trim(),
      });
      if (data.code !== 1200) {
        saveError.value = data.text || t('auto.saveFailed');
        return;
      }
      if (data.text) antdFeedback.message.success(data.text);
      revision++;
      draft.value = undefined;
      emit('success', !task.id);
    } catch {
      saveError.value = t('auto.saveFailed');
    } finally {
      saving.value = false;
    }
  }
  defineExpose({ open });
</script>
<style scoped>
  .task-body {
    max-height: calc(100dvh - 190px);
    overflow-y: auto;
    padding-inline: 4px;
  }
  .task-form {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 20px;
    margin-top: 20px;
  }
  .task-form .ant-form-item {
    margin-bottom: 16px;
    min-width: 0;
  }
  .task-form .ant-input-number {
    width: 100%;
  }
  .full {
    grid-column: 1/-1;
    margin-bottom: 12px;
  }
  .status {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 36px;
  }
  @media (max-width: 600px) {
    .task-form {
      grid-template-columns: minmax(0, 1fr);
      margin-top: 16px;
    }
    .task-form .ant-form-item {
      margin-bottom: 12px;
    }
  }
</style>
