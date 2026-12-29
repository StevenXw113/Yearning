<template>
  <div class="detail-toolbar"
    ><RouterLink :to="returnTo">{{
      fromHome ? $t('common.home.backHome') : '返回我的工单'
    }}</RouterLink></div
  >
  <a-alert v-if="error" type="error" :message="error" show-icon />
  <a-spin v-else-if="!ready" />
  <OrderProfile
    v-else
    :key="String(route.params.work_id)"
    @close="router.push(returnTo)"
  />
</template>
<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import { RouterLink, useRoute, useRouter } from 'vue-router';
  import { request, COMMON_URI, type Res } from '@/config/request';
  import { useOrderStore } from '@/store';
  import type { OrderTableData } from '@/types';
  import OrderProfile from '@/components/orderProfile/orderProfile.vue';
  const route = useRoute(),
    router = useRouter(),
    store = useOrderStore();
  const fromHome = computed(() => route.query.from === 'home');
  const returnTo = computed(() =>
    fromHome.value ? '/home/workplace' : '/server/order/common/list',
  );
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
