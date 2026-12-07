<template>
  <a-space direction="vertical" :size="12" style="width: 100%">
    <a-space :size="16">
      <span :style="{ color: state.color }">
        <component :is="state.icon" :spin="progress.status === 3" />
        {{ state.title }}
      </span>
      <span>{{ progress.ddl_method === 'gh-ost' ? 'gh-ost' : $t('order.ddl.native') }}</span>
    </a-space>
    <a-alert
      v-if="connectionStatus === 'CLOSED'"
      type="warning"
      show-icon
      :message="$t('order.execution.unavailable')"
    />
    <pre v-if="progress.detail" class="execution-detail">{{ progress.detail }}</pre>
    <span v-else-if="progress.status === 3">{{ $t('order.execution.waiting') }}</span>
  </a-space>
</template>

<script lang="ts" setup>
  import { computed, ref } from 'vue';
  import { useWebSocket } from '@vueuse/core';
  import { useUserStore } from '@/store';
  import { checkSchema, StateUsage } from '@/lib';
  import { COMMON_URI } from '@/config/request';
  import { wsHeartbeat } from '@/socket';

  const props = defineProps<{
    workId: string;
    initialStatus: number;
    initialMethod?: string;
  }>();
  const userStore = useUserStore();
  const progress = ref({
    status: props.initialStatus,
    ddl_method: props.initialMethod || 'native',
    detail: '',
  });
  const state = computed(() => StateUsage(progress.value.status));
  const url = computed(() =>
    checkSchema() + COMMON_URI + '/audit/order/progress?work_id=' + encodeURIComponent(props.workId),
  );
  const { status: connectionStatus } = useWebSocket(url, {
    autoReconnect: { retries: 3, delay: 1000 },
    heartbeat: wsHeartbeat(),
    protocols: [userStore.account.token],
    onMessage: (_, event) => {
      progress.value = JSON.parse(event.data);
    },
  });
</script>

<style scoped>
  .execution-detail {
    max-height: 320px;
    margin: 0;
    overflow: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
