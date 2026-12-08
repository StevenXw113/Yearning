<template>
  <a-alert v-if="error" type="error" :message="error" show-icon />
  <a-spin v-else-if="!ready" />
  <template v-else
    ><div class="detail-toolbar"
      ><RouterLink to="/server/order/common/list">返回我的工单</RouterLink></div
    ><OrderProfile
      :key="String(route.params.work_id)"
      @close="router.push('/server/order/common/list')"
  /></template>
</template>
<script setup lang="ts">
  import { ref, watch } from 'vue';
  import { RouterLink, useRoute, useRouter } from 'vue-router';
  import { request, COMMON_URI, type Res } from '@/config/request';
  import { useOrderStore } from '@/store';
  import type { OrderTableData } from '@/types';
  import OrderProfile from '@/components/orderProfile/orderProfile.vue';
  const route = useRoute(),
    router = useRouter(),
    store = useOrderStore();
  const ready = ref(false),
    error = ref('');
  let version = 0;
  watch(
    () => route.params.work_id,
    async (id) => {
      const current = ++version;
      ready.value = false;
      error.value = '';
      try {
        const { data } = await request.get<Res<{ order: OrderTableData }>>(
          `${COMMON_URI}/fetch/sql`,
          { params: { work_id: id }, feedback: 'local' },
        );
        if (current !== version) return;
        if (data.code !== 1200 || !data.payload?.order)
          throw new Error(data.text || '无法读取工单');
        store.ORDER_STORE(data.payload.order);
        ready.value = true;
      } catch (err) {
        if (current === version)
          error.value = err instanceof Error ? err.message : '无法读取工单';
      }
    },
    { immediate: true },
  );
</script>
<style scoped>
  .detail-toolbar {
    margin-bottom: 12px;
  }
</style>
