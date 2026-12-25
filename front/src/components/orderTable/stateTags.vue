<template>
  <a-tag :color="desc.color">
    <template #icon>
      <component :is="desc.icon" :spin="desc.color === '#408B9B'"></component>
    </template>
    {{ desc.title }}
  </a-tag>
  <span
    v-if="queueReason && queueState && queueState !== 'done'"
    class="queue-reason"
    role="status"
    >{{ queueReason }}</span
  >
</template>

<script setup lang="ts">
  import { computed } from 'vue';
  import { StateUsage } from '@/lib';
  import { useI18n } from 'vue-i18n';
  import { OrderState } from '@/types';

  const props = defineProps<{
    state: number;
    queueState?: string;
    queueReason?: string;
    needsDbaInput?: boolean;
    sqlReady?: boolean;
  }>();

  const { t } = useI18n();
  const desc = computed(() => {
    const state = StateUsage(props.state);
    if (props.queueState === 'unknown')
      return { ...state, title: t('order.queue.unknown') };
    if (props.queueState === 'blocked')
      return { ...state, title: t('order.queue.blocked') };
    if (
      props.state === OrderState.WAIT &&
      ['queued', 'sequenced', 'claimed'].includes(props.queueState ?? '')
    )
      return { ...state, title: t('order.queue.waiting') };
    if (
      props.state === OrderState.WAIT &&
      props.needsDbaInput &&
      !props.sqlReady
    ) {
      return { ...state, title: t('order.example.waiting') };
    }
    return state;
  });
</script>

<style scoped>
  .queue-reason {
    display: block;
    max-width: 240px;
    white-space: normal;
    font-size: 12px;
    color: var(--ant-color-text-secondary);
  }
</style>
