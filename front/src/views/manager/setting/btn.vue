<template>
  <a-button type="primary" :loading="saving" @click="save">{{
    $t('common.save')
  }}</a-button>
</template>

<script setup lang="ts">
  import { updateSettingInfo, Settings } from '@/apis/setting';
  import { inject, ref, type Ref } from 'vue';
  const config = inject<Ref<Settings>>('config')!;
  const saving = ref(false);
  const save = async () => {
    if (saving.value) return;
    saving.value = true;
    try {
      await updateSettingInfo(config.value);
    } catch {
      // Request interceptor shows the failure; keep the unsaved form intact.
    } finally {
      saving.value = false;
    }
  };
</script>

<style scoped></style>
