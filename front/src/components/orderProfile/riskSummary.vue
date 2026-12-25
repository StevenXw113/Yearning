<template>
  <a-tag v-if="compact" :color="color">{{ label }}</a-tag>
  <section
    v-else-if="risk"
    class="change-risk"
    :class="{ elevated: level >= 3 }"
    :aria-label="$t('order.risk.title')"
  >
    <a-space wrap>
      <a-tag :color="color">{{ label }}</a-tag>
      <strong v-if="risk.requires_dba">{{ $t('order.risk.dba') }}</strong>
      <span
        >{{ $t('order.risk.impact') }}：{{
          risk.impact == null
            ? $t('order.risk.unknown')
            : `${risk.impact} ${$t(`order.risk.${risk.unit}`)}`
        }}</span
      >
      <span
        >{{ $t('order.risk.objects') }}：{{
          risk.objects?.join(', ') || $t('order.risk.unresolved')
        }}</span
      >
    </a-space>
    <div v-if="risk.reasons?.length">{{
      risk.reasons.map((reason) => $t(`order.risk.${reason}`)).join(' · ')
    }}</div>
    <details>
      <summary
        >{{ $t('order.risk.snapshot') }} · v{{ risk.version }} · #{{
          risk.rule_id
        }}
        · {{ risk.rules_digest.slice(0, 12) }}</summary
      >
      <div
        >{{ $t('order.risk.thresholds') }}：{{ $t('order.risk.3') }} ≥
        {{ risk.policy.high }} · {{ $t('order.risk.4') }} ≥
        {{ risk.policy.critical }} · {{ $t('order.risk.dbaFrom') }}：{{
          $t(`order.risk.${risk.policy.dba_from}`)
        }}</div
      >
      <div v-if="risk.hits?.length"
        >{{ $t('order.risk.hits') }}：{{ risk.hits.join(', ') }}</div
      >
    </details>
  </section>
</template>
<script lang="ts" setup>
  import { computed } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { ChangeReview } from '@/types';
  const props = defineProps<{ review: ChangeReview; compact?: boolean }>();
  const { t } = useI18n();
  const risk = computed(() => props.review.risk_snapshot);
  const level = computed(() => props.review.risk_level || 0);
  const color = computed(
    () => ['default', 'green', 'blue', 'orange', 'red'][level.value],
  );
  const label = computed(() => t(`order.risk.${level.value}`));
</script>
<style scoped>
  .change-risk {
    margin: 12px 0;
    padding: 10px 14px;
    line-height: 1.8;
    overflow-wrap: anywhere;
    background: var(--ant-color-fill-quaternary, rgba(22, 119, 255, 0.05));
    border-left: 3px solid #4096ff;
  }
  .elevated {
    border-color: #d46b08;
    background: rgba(250, 140, 22, 0.09);
  }
  .change-risk strong {
    color: #cf3c23;
  }
  .change-risk summary {
    cursor: pointer;
    font-size: 12px;
    opacity: 0.8;
  }
</style>
