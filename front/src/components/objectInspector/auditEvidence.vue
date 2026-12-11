<template>
  <details v-if="visible" class="audit-evidence">
    <summary>{{ $t('order.evidence.title') }}</summary>
    <p>{{ $t('order.evidence.notice') }}</p>
    <ul v-if="findings?.length">
      <li v-for="(finding, index) in findings" :key="index">
        <strong
          >{{ finding.rule_id }} · {{ finding.status }} ·
          {{ finding.action }}</strong
        >
        <span>{{ finding.message }}</span>
        <small v-if="finding.reason">{{ finding.reason }}</small>
      </li>
    </ul>
    <pre v-if="plan">{{ JSON.stringify(plan, null, 2) }}</pre>
  </details>
</template>
<script setup lang="ts">
  import { computed } from 'vue';
  import type { AuditFinding } from '@/types';
  const props = defineProps<{ findings?: AuditFinding[]; plan?: unknown }>();
  const visible = computed(() => Boolean(props.findings?.length || props.plan));
</script>
<style scoped>
  .audit-evidence {
    margin-block: 8px;
    max-width: 100%;
  }
  summary {
    cursor: pointer;
    padding: 8px 0;
  }
  li {
    margin-block: 8px;
    overflow-wrap: anywhere;
  }
  li span,
  li small {
    display: block;
  }
  pre {
    max-height: 360px;
    overflow: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: 12px;
  }
</style>
