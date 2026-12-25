<template>
  <a-skeleton
    v-if="loading"
    :title="false"
    :paragraph="{ rows: 3 }"
  />
  <ListApp v-else-if="active" :id="110" type="query" />
  <template v-else>
    <section
      v-show="directCount !== 0 || (!failed && !options.length)"
      class="direct-query"
    >
      <ListApp
        :id="110"
        type="query"
        :direct-only="failed || policy?.status"
        @loaded="directCount = $event"
      />
    </section>
    <a-alert
      v-if="failed"
      type="error"
      show-icon
      :message="$t('db.list.failed')"
    >
      <template #action
        ><a-button size="small" @click="load">{{
          $t('common.refresh')
        }}</a-button></template
      >
    </a-alert>
    <QueryOrder
      v-else-if="policy?.status && options.length"
      :options="options"
      :is-export="policy.export"
    />
  </template>
</template>

<script lang="ts" setup>
  import { onMounted, ref } from 'vue';
  import { onBeforeRouteLeave } from 'vue-router';
  import {
    checkIsQuery,
    type IQueryStatus,
    queryPostOrder,
    queryStatus,
  } from '@/apis/query';
  import { type ISource, querySourceList } from '@/apis/source';
  import ListApp from './listApp.vue';
  import QueryOrder from './queryOrder.vue';

  const directCount = ref<number>();
  const options = ref<ISource[]>([]);
  const policy = ref<IQueryStatus>();
  const active = ref(false);
  const loading = ref(true);
  const failed = ref(false);
  const starting = ref(false);

  async function load() {
    loading.value = true;
    failed.value = false;
    try {
      const { data } = await queryStatus();
      if (data.code !== 1200 || typeof data.payload !== 'boolean')
        throw new Error('query status');
      active.value = !data.payload;
      if (active.value) return;
      const [settings, sources] = await Promise.all([
        checkIsQuery(),
        querySourceList('query_apply'),
      ]);
      if (
        settings.data.code !== 1200 ||
        typeof settings.data.payload?.status !== 'boolean' ||
        sources.data.code !== 1200 ||
        !Array.isArray(sources.data.payload)
      )
        throw new Error('query sources');
      policy.value = settings.data.payload;
      options.value = sources.data.payload.filter(
        (source) => !source.test_exempt,
      );
    } catch {
      active.value = false;
      failed.value = true;
    } finally {
      loading.value = false;
    }
  }

  // 仅在用户选择免审核的非测试源时创建会话，浏览列表不产生工单。
  onBeforeRouteLeave(async (to) => {
    if (
      to.name !== 'apply/query' ||
      active.value ||
      failed.value ||
      policy.value?.status !== false ||
      !options.value.some((source) => source.source_id === to.query.source_id)
    )
      return;
    if (starting.value) return false;
    starting.value = true;
    try {
      const { data } = await queryPostOrder({
        source_id: '',
        text: '',
        export: policy.value.export ? 1 : 0,
      });
      if (data.code !== 1200) return false;
      active.value = true;
    } catch {
      failed.value = true;
      return false;
    } finally {
      starting.value = false;
    }
  });
  onMounted(load);
</script>

<style scoped>
  .direct-query:not(:last-child) {
    margin-block-end: 20px;
  }
</style>
