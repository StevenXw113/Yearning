<template>
  <section v-if="visible" class="execution-plan">
    <div class="plan-toolbar">
      <strong>{{ t('order.objects.plan') }}</strong>
      <a-button
        size="small"
        type="text"
        :aria-label="t('order.objects.collapse')"
        @click="clear"
        ><CloseOutlined
      /></a-button>
    </div>
    <a-alert v-if="error" type="error" :message="error" show-icon />
    <a-spin v-else :spinning="loading">
      <pre>{{ result }}</pre>
    </a-spin>
  </section>
</template>
<script setup lang="ts">
  import { onBeforeUnmount, ref, watch } from 'vue';
  import { CloseOutlined } from '@ant-design/icons-vue';
  import { useI18n } from 'vue-i18n';
  import { inspectObject } from '@/apis/objects';
  const props = defineProps<{ sourceId: string; database: string }>();
  const { t } = useI18n();
  const visible = ref(false),
    loading = ref(false),
    error = ref(''),
    result = ref('');
  let controller: AbortController | undefined;
  function clear() {
    controller?.abort();
    visible.value = false;
    loading.value = false;
    result.value = '';
    error.value = '';
  }
  async function show(sql: string) {
    clear();
    visible.value = true;
    if (!props.sourceId || !props.database || !sql.trim()) {
      error.value = t('order.objects.plan.required');
      return;
    }
    const request = new AbortController();
    controller = request;
    loading.value = true;
    try {
      const { data } = await inspectObject(
        {
          source_id: props.sourceId,
          data_base: props.database,
          object: '',
          tab: 'plan',
          sql,
        },
        request.signal,
      );
      if (request.signal.aborted) return;
      if (data.code !== 1200) {
        error.value = data.text;
        return;
      }
      result.value = data.payload.rows
        .map((row) =>
          Object.entries(row)
            .map(([key, value]) => {
              if (typeof value === 'string') {
                try {
                  return `${key}:\n${JSON.stringify(JSON.parse(value), null, 2)}`;
                } catch {
                  return `${key}: ${value}`;
                }
              }
              return `${key}: ${JSON.stringify(value, null, 2)}`;
            })
            .join('\n'),
        )
        .join('\n\n');
    } catch {
      if (!request.signal.aborted) error.value = t('order.objects.failed');
    } finally {
      if (controller === request) loading.value = false;
    }
  }
  watch([() => props.sourceId, () => props.database], clear);
  onBeforeUnmount(clear);
  defineExpose({ show, clear });
</script>
<style scoped>
  .execution-plan {
    margin: 12px 0;
    border-top: 1px solid var(--ui-border);
  }
  .plan-toolbar {
    display: flex;
    justify-content: space-between;
    align-items: center;
    font-size: 13px;
    padding: 8px 0;
  }
  pre {
    max-height: 320px;
    min-height: 48px;
    margin: 0;
    padding: 8px;
    overflow: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: 12px;
  }
</style>
