<template>
  <a-form
    layout="vertical"
    :model="config[section]"
    :disabled="saving || testing"
    @submit.prevent
  >
    <Basic
      v-if="section === 'message'"
      v-model="config.message"
      :saved="savedMessage"
      :busy="saving || testing"
      @testing="testing = $event"
    />
    <Advanced v-else v-model="config.other" :disabled="saving" />
    <a-alert
      v-if="section === 'other' && closingQueries"
      type="warning"
      show-icon
      :message="t('setting.stopReview')"
    />
    <a-alert v-if="error" type="error" show-icon :message="error" />
    <div class="form-actions">
      <a-button
        type="primary"
        :disabled="!dirty || testing"
        :loading="saving"
        @click="save"
        >{{ t('setting.save.' + section) }}</a-button
      >
      <a-button :disabled="!dirty || saving || testing" @click="reset">{{
        t('setting.reset')
      }}</a-button>
      <span v-if="saved && !dirty" role="status">{{ t('setting.saved') }}</span>
    </div>
  </a-form>
</template>
<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { updateSettingInfo, type Settings } from '@/apis/setting';
  import Basic from './basic.vue';
  import Advanced from './advanced.vue';
  const props = defineProps<{
    section: 'message' | 'other';
  }>();
  const config = defineModel<Settings>({ required: true });
  const emit = defineEmits<{ dirty: [value: boolean] }>();
  const { t } = useI18n();
  const saving = ref(false);
  const testing = ref(false);
  const saved = ref(false);
  const error = ref('');
  const snapshot = computed(() => JSON.stringify(config.value[props.section]));
  const baseline = ref(snapshot.value);
  const savedMessage = computed<Settings['message']>(() =>
    JSON.parse(baseline.value),
  );
  const closingQueries = computed(
    () => !config.value.other.query && JSON.parse(baseline.value).query,
  );
  const dirty = computed(() => snapshot.value !== baseline.value);
  watch(dirty, (value) => emit('dirty', value));
  watch(snapshot, () => {
    error.value = '';
    if (dirty.value) saved.value = false;
  });
  function reset() {
    config.value[props.section] = JSON.parse(baseline.value);
    saved.value = false;
  }
  async function save() {
    if (saving.value || testing.value || !dirty.value) return;
    saving.value = true;
    error.value = '';
    const { section } = props;
    try {
      const { data } = await updateSettingInfo(
        section === 'message'
          ? { message: config.value.message }
          : { other: config.value.other },
      );
      if (data.code !== 1200) {
        error.value = data.text || t('setting.saveFailed');
        return;
      }
      if (section === 'message') {
        config.value.message.key = '';
        config.value.message.password = '';
      }
      baseline.value = snapshot.value;
      saved.value = true;
    } catch {
      error.value = t('setting.saveFailed');
    } finally {
      saving.value = false;
    }
  }
</script>
<style scoped>
  .form-actions span {
    color: var(--ui-text-muted);
    font-size: 13px;
  }
</style>
