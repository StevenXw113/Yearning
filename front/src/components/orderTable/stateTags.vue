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
  import { changeStatus } from '@/lib';
  const props = defineProps<{
    state: number;
    queueState?: string;
    queueReason?: string;
    needsDbaInput?: boolean;
    sqlReady?: boolean;
  }>();

  const desc = computed(() => changeStatus(props));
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
