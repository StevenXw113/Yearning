<template>
  <a-spin :spinning="loading">
    <a-alert
      v-if="error"
      type="error"
      show-icon
      :message="error"
      class="revision-notice"
    >
      <template #action>
        <a-button v-if="!revisions" size="small" @click="load">
          {{ $t('order.revision.reload') }}
        </a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="profile?.can_revise"
      type="info"
      show-icon
      :message="$t('order.revision.tips')"
      class="revision-notice"
    />
    <a-empty
      v-if="!loading && !history.length && !error"
      :description="$t('order.revision.empty')"
    />
    <template v-if="history.length">
      <a-form layout="vertical">
        <a-form-item :label="$t('order.revision.baseline')">
          <a-select v-model:value="selectedVersion" class="revision-select">
            <a-select-option
              v-for="item in history"
              :key="item.version"
              :value="item.version"
            >
              {{ revisionLabel(item.version) }} · {{ item.username }} ·
              {{ item.time }}
            </a-select-option>
          </a-select>
        </a-form-item>
        <a-row :gutter="[16, 16]">
          <a-col :xs="24" :lg="12">
            <a-card size="small" :title="revisionLabel(selectedVersion)">
              <pre class="revision-sql">{{ baseline?.sql }}</pre>
            </a-card>
          </a-col>
          <a-col :xs="24" :lg="12">
            <a-card
              size="small"
              :title="
                $t(
                  profile?.can_revise
                    ? 'order.revision.final'
                    : 'order.revision.current',
                )
              "
            >
              <a-textarea
                v-if="profile?.can_revise"
                v-model:value="draft"
                :aria-label="$t('order.revision.final')"
                :auto-size="{ minRows: 12, maxRows: 24 }"
                class="revision-editor"
              />
              <pre v-else class="revision-sql">{{ latestSQL }}</pre>
            </a-card>
          </a-col>
        </a-row>
        <template v-if="profile?.can_revise">
          <a-form-item
            :label="$t('order.revision.reason')"
            required
            class="revision-reason"
          >
            <a-textarea
              v-model:value="reason"
              :aria-label="$t('order.revision.reason')"
              :placeholder="$t('order.revision.reason.placeholder')"
              :auto-size="{ minRows: 2, maxRows: 5 }"
              :maxlength="2000"
              show-count
            />
          </a-form-item>
          <a-button
            type="primary"
            :loading="saving"
            :disabled="!draft.trim() || !reason.trim() || draft === latestSQL"
            @click="save"
            >{{ $t('order.revision.save') }}</a-button
          >
        </template>
      </a-form>
      <a-collapse class="revision-history">
        <a-collapse-panel key="history" :header="$t('order.revision.history')">
          <a-timeline>
            <a-timeline-item v-for="item in history" :key="item.version">
              <strong>{{ revisionLabel(item.version) }}</strong>
              <div>{{ item.username }} · {{ item.time }}</div>
              <p>{{ item.reason }}</p>
            </a-timeline-item>
          </a-timeline>
        </a-collapse-panel>
      </a-collapse>
    </template>
  </a-spin>
</template>

<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import { App } from 'ant-design-vue';
  import { useI18n } from 'vue-i18n';
  import {
    getSQLRevisions,
    reviseOrderSQL,
    type SQLRevision,
    type SQLRevisionProfile,
  } from '@/apis/orderPostApis';

  const props = defineProps<{ workId: string; revisions?: SQLRevision[] }>();
  const emit = defineEmits(['saved']);
  const { t } = useI18n();
  const { message } = App.useApp();
  const profile = ref<SQLRevisionProfile>();
  const history = ref<SQLRevision[]>([]);
  const selectedVersion = ref(0);
  const loading = ref(false);
  const saving = ref(false);
  const error = ref('');
  const draft = ref('');
  const reason = ref('');
  let requestVersion = 0;

  const latestSQL = computed(
    () => history.value[history.value.length - 1]?.sql || '',
  );
  const baseline = computed(() =>
    history.value.find((item) => item.version === selectedVersion.value),
  );
  const revisionLabel = (version: number) =>
    version === 0
      ? t('order.revision.original')
      : t('order.revision.version', { version });

  const setHistory = (items: SQLRevision[]) => {
    history.value = [...items].sort((a, b) => a.version - b.version);
    selectedVersion.value =
      history.value[Math.max(0, history.value.length - 2)]?.version || 0;
    draft.value = latestSQL.value;
    reason.value = '';
  };

  const load = async () => {
    const version = ++requestVersion;
    error.value = '';
    profile.value = undefined;
    if (props.revisions !== undefined) {
      setHistory(props.revisions);
      loading.value = false;
      return;
    }
    loading.value = true;
    try {
      const { data } = await getSQLRevisions(props.workId);
      if (version !== requestVersion) return;
      if (data.code !== 1200) {
        error.value = data.text;
        return;
      }
      profile.value = data.payload;
      setHistory(data.payload.revisions);
    } catch {
      if (version === requestVersion) error.value = t('order.revision.failed');
    } finally {
      if (version === requestVersion) loading.value = false;
    }
  };

  const save = async () => {
    if (!profile.value?.can_revise || saving.value) return;
    if (!draft.value.trim() || !reason.value.trim()) {
      error.value = t('order.revision.required');
      return;
    }
    if (draft.value === latestSQL.value) {
      error.value = t('order.revision.unchanged');
      return;
    }
    saving.value = true;
    error.value = '';
    try {
      const { data } = await reviseOrderSQL({
        work_id: props.workId,
        base_revision: profile.value.revision,
        sql: draft.value,
        reason: reason.value.trim(),
      });
      if (data.code !== 1200) {
        error.value = data.text;
        return;
      }
      message.success(t('order.revision.saved'));
      await load();
      emit('saved');
    } catch {
      error.value = t('order.revision.save.failed');
    } finally {
      saving.value = false;
    }
  };

  watch(() => [props.workId, props.revisions], load, { immediate: true });
  defineExpose({ reload: load });
</script>

<style scoped>
  .revision-notice,
  .revision-history {
    margin-bottom: 16px;
  }
  .revision-history,
  .revision-reason {
    margin-top: 16px;
  }
  .revision-select {
    width: 100%;
    max-width: 640px;
  }
  .revision-sql {
    min-height: 220px;
    max-height: 520px;
    margin: 0;
    overflow: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .revision-sql,
  .revision-editor {
    font-family: Consolas, Monaco, monospace;
  }
</style>
