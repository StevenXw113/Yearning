<template>
  <a-skeleton v-if="loading" active />
  <a-alert
    v-else-if="!current"
    type="error"
    show-icon
    :message="t('ruleSetUnavailable')"
  >
    <template #action
      ><a-button @click="load()">{{
        t('common.retryLoad')
      }}</a-button></template
    >
  </a-alert>
  <div v-else class="policy">
    <div class="policy-header" :inert="busy || undefined">
      <div class="policy-select">
        <template v-if="!copying">
          <label for="rule-set">{{ t('rulePolicy') }}</label>
          <a-select
            id="rule-set"
            class="set-field"
            show-search
            option-filter-prop="label"
            :aria-label="t('rulePolicy')"
            :value="current.id"
            :options="options"
            @update:value="choose"
          />
          <span class="version">{{
            t('ruleVersion', { version: current.version })
          }}</span>
        </template>
        <strong v-else>{{ t('ruleSetCopy') }} · {{ current.desc }}</strong>
      </div>
      <div class="policy-actions">
        <a-button v-if="copying" @click="cancelCopy">{{
          t('common.cancel')
        }}</a-button>
        <template v-else>
          <a-button :disabled="!form" @click="startCopy"
            ><template #icon><CopyOutlined /></template
            >{{ t('ruleSetCopy') }}</a-button
          >
          <a-button
            :disabled="!form"
            :loading="form?.historyLoading"
            @click="form?.onHistory()"
            ><template #icon><HistoryOutlined /></template
            >{{ t('ruleHistory') }}</a-button
          >
          <a-button
            type="text"
            :title="dirty ? t('ruleFinishFirst') : undefined"
            :disabled="dirty"
            @click="openImport"
            ><template #icon><ImportOutlined /></template
            >{{ t('ruleSetImport') }}</a-button
          >
          <a-button
            type="text"
            :title="dirty ? t('ruleFinishFirst') : undefined"
            :disabled="dirty"
            @click="onExport(current)"
            ><template #icon><ExportOutlined /></template
            >{{ t('ruleSetExport') }}</a-button
          >
          <a-popconfirm
            v-if="!current.default_key"
            :disabled="!!refCount || dirty"
            :title="t('ruleDeleteConfirm')"
            @confirm="onDelete(current)"
          >
            <a-button type="text" danger :disabled="!!refCount || dirty">{{
              t('common.delete')
            }}</a-button>
          </a-popconfirm>
        </template>
      </div>
      <div v-if="copying || !current.default_key" class="policy-select">
        <label for="rule-set-name">{{ t('rulePolicyName') }}</label>
        <a-input
          id="rule-set-name"
          ref="nameField"
          v-model:value="desc"
          class="set-field"
          data-testid="rule-set-name"
          :placeholder="t('manifestNameRequired')"
        />
      </div>
    </div>
    <div v-if="!copying" class="references" :class="{ expanded }">
      <DatabaseOutlined />
      <span>{{ t('ruleRefSources') }} ({{ refCount }})</span>
      <span v-for="source in sources" class="source" :key="source">{{
        source
      }}</span>
      <a-button
        v-if="current.ref_sources?.length"
        class="expand-sources"
        :class="{ few: current.ref_sources.length <= 3 }"
        type="link"
        size="small"
        :aria-expanded="expanded"
        @click="expanded = !expanded"
      >
        <template v-if="expanded">{{ t('ruleLessSources') }}</template>
        <template v-else
          ><span v-if="current.ref_sources.length > 3" class="more">{{
            t('ruleMoreSources', { count: current.ref_sources.length - 3 })
          }}</span
          ><span class="all">{{ t('ruleShowSources') }}</span></template
        >
      </a-button>
      <span v-if="refCount && !current.default_key">{{
        t('ruleRefDeleteHint')
      }}</span>
    </div>
    <Rules
      ref="form"
      v-if="
        isDefinition(current.definition, manifest.dialect) &&
        manifest.rules?.length
      "
      :key="`${current.id}:${current.version}:${reset}`"
      :manifest="manifest"
      :record="current"
      :is-add="copying"
      v-model:desc="desc"
      @name-required="nameField?.focus()"
      @ok="load"
    />
    <a-alert v-else type="error" :message="t('manifestInvalid')" show-icon />
  </div>
  <a-modal
    v-model:open="importOpen"
    :title="`${t('ruleSetImport')} · ${manifest.name}`"
    :confirm-loading="importLoading"
    :closable="!importLoading"
    :mask-closable="!importLoading"
    :keyboard="!importLoading"
    :cancel-button-props="{ disabled: importLoading }"
    @ok="saveImport"
  >
    <a-form layout="vertical">
      <a-form-item :label="t('common.table.name')" required
        ><a-input v-model:value="importDesc"
      /></a-form-item>
      <a-form-item :label="t('ruleSetFile')" required>
        <a-upload
          accept=".json"
          :before-upload="onImportFile"
          :max-count="1"
          :show-upload-list="false"
        >
          <a-button>{{ importFileName || t('ruleSetSelectFile') }}</a-button>
        </a-upload>
      </a-form-item>
      <a-alert
        type="info"
        show-icon
        :message="t('ruleSetImportTips', { name: manifest.name })"
      />
    </a-form>
  </a-modal>
</template>
<script setup lang="ts">
  import { computed, nextTick, onMounted, ref, shallowRef, watch } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { App } from 'ant-design-vue';
  import {
    deleteRules,
    exportRuleSet,
    getRuleSets,
    importRuleSet,
    isDefinition,
    type RuleSet,
    type RuleManifest,
  } from '@/apis/rules';
  import {
    CopyOutlined,
    HistoryOutlined,
    DatabaseOutlined,
    ImportOutlined,
    ExportOutlined,
  } from '@ant-design/icons-vue';
  import Rules from './rules.vue';

  const props = defineProps<{ manifest: RuleManifest }>();
  const { t } = useI18n();
  const { message, modal } = App.useApp();
  const form = ref<InstanceType<typeof Rules>>();
  const nameField = ref<{ focus: () => void }>();
  const expanded = ref(false);
  const deleting = ref(false);
  const busy = computed(
    () => !!form.value?.saving || deleting.value || importLoading.value,
  );
  const dirty = computed(() => !!form.value?.dirty);
  function canLeave(): boolean | Promise<boolean> {
    if (busy.value) {
      message.warning(t('rulePending'));
      return false;
    }
    if (!dirty.value) return true;
    return new Promise((resolve) => {
      modal.confirm({
        title: t('ruleDiscardTitle'),
        content: t('ruleDiscardBody'),
        okText: t('ruleDiscard'),
        cancelText: t('ruleKeepEditing'),
        okType: 'danger',
        autoFocusButton: 'cancel',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      });
    });
  }
  function beforeUnload(event: BeforeUnloadEvent) {
    event.preventDefault();
    event.returnValue = true;
  }
  defineExpose({ canLeave });
  const loading = ref(true);
  const sets = shallowRef<RuleSet[]>([]);
  const current = shallowRef<RuleSet>();
  const desc = ref('');
  const copying = ref(false);
  const reset = ref(0);
  const sources = computed(() =>
    expanded.value
      ? current.value?.ref_sources
      : current.value?.ref_sources?.slice(0, 3),
  );
  const refCount = computed(
    () => current.value?.ref_count ?? current.value?.ref_sources?.length ?? 0,
  );
  const options = computed(() =>
    sets.value.map((item) => ({
      value: item.id,
      label: item.default_key
        ? `${t('ruleSystemDefault')} · ${item.desc}`
        : item.desc,
    })),
  );

  async function choose(id: number) {
    if (id !== current.value?.id && (await canLeave())) select(id);
  }
  function select(id?: number) {
    expanded.value = false;
    current.value =
      sets.value.find((item) => item.id === id) ??
      sets.value.find((item) => item.default_key === props.manifest.dialect);
    copying.value = false;
    desc.value = current.value?.desc ?? '';
  }
  async function load(id?: number) {
    loading.value = true;
    current.value = undefined;
    try {
      const { data } = await getRuleSets();
      if (data.code !== 1200) return;
      const { dialect, scope } = props.manifest;
      sets.value = (data.payload ?? [])
        .filter(
          (item) =>
            item.dialect === dialect &&
            item.scope === scope &&
            item.id > 0 &&
            item.version > 0 &&
            (!item.default_key || item.default_key === dialect),
        )
        .sort((a, b) => Number(!!b.default_key) - Number(!!a.default_key));
      select(id);
    } catch {
      // 刷新失败不得继续用陈旧版本编辑。
      sets.value = [];
    } finally {
      loading.value = false;
    }
  }
  onMounted(load);
  async function startCopy() {
    copying.value = true;
    if (desc.value === current.value?.desc) desc.value = '';
    await nextTick();
    nameField.value?.focus();
  }
  async function cancelCopy() {
    if (!(await canLeave())) return;
    select(current.value?.id);
    reset.value++;
  }

  async function onDelete(record: RuleSet) {
    if (record.default_key || refCount.value || dirty.value || busy.value)
      return;
    deleting.value = true;
    try {
      const { data } = await deleteRules({
        id: record.id,
        version: record.version,
      });
      if (data.code === 1200) await load();
    } finally {
      deleting.value = false;
    }
  }
  async function onExport(record: RuleSet) {
    const { data } = await exportRuleSet(record.id);
    if (data.code !== 1200) return;
    if (!isDefinition(data.payload, props.manifest.dialect)) {
      message.error(t('manifestInvalid'));
      return;
    }
    const blob = new Blob([JSON.stringify(data.payload, null, 2)], {
      type: 'application/json',
    });
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = `${record.desc}.ruleset.json`;
    link.click();
    URL.revokeObjectURL(link.href);
  }

  const importOpen = ref(false);
  const importDesc = ref('');
  const importRaw = ref('');
  const importFileName = ref('');
  const importLoading = ref(false);
  watch(
    () => dirty.value || busy.value,
    (protect, _, cleanup) => {
      if (!protect) return;
      window.addEventListener('beforeunload', beforeUnload);
      cleanup(() => window.removeEventListener('beforeunload', beforeUnload));
    },
  );
  let fileRequest = 0;
  function openImport() {
    fileRequest++;
    importDesc.value = importRaw.value = importFileName.value = '';
    importOpen.value = true;
  }
  async function onImportFile(file: File) {
    const request = ++fileRequest;
    importRaw.value = importFileName.value = '';
    try {
      const raw = await file.text();
      if (request !== fileRequest) return false;
      if (!isDefinition(JSON.parse(raw), props.manifest.dialect)) {
        message.error(t('ruleSetInvalidFile', { name: props.manifest.name }));
        return false;
      }
      importRaw.value = raw;
      importFileName.value = file.name;
    } catch {
      message.error(t('ruleSetInvalidJson'));
    }
    return false;
  }
  async function saveImport() {
    if (importLoading.value) return;
    if (!importDesc.value.trim() || !importRaw.value) {
      message.warning(t('ruleSetImportRequired'));
      return;
    }
    importLoading.value = true;
    try {
      const { data } = await importRuleSet(
        importDesc.value.trim(),
        importRaw.value,
        props.manifest.dialect,
      );
      if (data.code !== 1200) return;
      message.success(t('ruleSetImportDone'));
      importOpen.value = false;
      await load(data.payload.id);
    } finally {
      importLoading.value = false;
    }
  }
</script>
<style scoped>
  .policy {
    container-type: inline-size;
  }
  .policy-header,
  .policy-actions,
  .policy-select,
  .references {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .policy-header {
    justify-content: space-between;
    gap: 12px;
  }
  .policy-select {
    flex-wrap: nowrap;
  }
  .policy-select label,
  .version {
    flex: none;
  }
  .policy-select label {
    font-weight: 600;
  }
  .policy-select:last-child {
    flex-basis: 100%;
    margin-bottom: 8px;
  }
  .set-field {
    width: 280px;
    max-width: 100%;
  }
  .version,
  .references {
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  .references {
    gap: 6px 12px;
    margin: 10px 0 14px;
  }
  .expand-sources.few,
  .expand-sources .all {
    display: none;
  }
  .policy-header + .references {
    margin-bottom: 8px;
  }
  @container (max-width:640px) {
    .policy-select {
      width: 100%;
    }
    .set-field {
      flex: 1;
      min-width: 130px;
    }
    .references:not(.expanded) .source,
    .expand-sources .more {
      display: none;
    }
    .expand-sources.few,
    .expand-sources .all {
      display: inline;
    }
    .policy-actions {
      gap: 4px;
    }
    .policy-actions :deep(.ant-btn-icon),
    .policy-actions :deep(.anticon) {
      display: none;
    }
    .policy-actions :deep(.ant-btn .anticon + span) {
      margin: 0;
    }
    .policy-select {
      flex-wrap: wrap;
    }
    .policy-actions :deep(.ant-btn) {
      padding-inline: 8px;
    }
  }
</style>
