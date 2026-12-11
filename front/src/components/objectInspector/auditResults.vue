<template>
  <a-collapse
    v-if="records.length"
    ghost
    :default-active-key="['audit']"
    class="audit-results"
  >
    <a-collapse-panel key="audit" :header="$t('order.objects.audit')">
      <c-table :tbl-ref="table" row-key="sql" />
      <AuditEvidence
        v-for="(record, index) in records"
        :key="index"
        :findings="record.findings"
        :plan="record.plan"
      />
    </a-collapse-panel>
  </a-collapse>
</template>
<script setup lang="ts">
  import { computed } from 'vue';
  import AuditEvidence from './auditEvidence.vue';
  import type { SQLTesting } from '@/types';
  import type { tableRef } from '@/components/table';
  import JunoMixin from '@/mixins/juno';
  const props = defineProps<{ records: SQLTesting[] }>();
  const { col } = JunoMixin();
  const table = computed<tableRef>(() => ({
    col,
    data: props.records,
    pageCount: props.records.length,
    defaultPageSize: 10,
    resizable: true,
  }));
</script>
<style scoped>
  .audit-results {
    margin-top: 8px;
  }
  .audit-results :deep(.ant-collapse-content-box) {
    padding: 0 !important;
  }
</style>
