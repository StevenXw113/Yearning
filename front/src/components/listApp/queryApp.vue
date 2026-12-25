<template>
  <a-skeleton
    v-if="active === undefined"
    :title="false"
    :paragraph="{ rows: 3 }"
  />
  <ListApp v-else-if="active" :id="110" type="query" />
  <template v-else>
    <section
      v-show="directCount !== 0 || (!loading && !failed && !options.length)"
      class="direct-query"
    >
      <h3 v-if="directCount">{{ $t('query.test.direct') }}</h3>
      <ListApp
        :id="110"
        type="query"
        direct-only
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
    <template v-else-if="!loading && options.length">
      <QueryOrder
        v-if="policy?.status"
        :options="options"
        :is-export="policy.export"
      />
      <a-button
        v-else
        type="primary"
        :loading="starting"
        @click="startSession"
        >{{ $t('query.session.start') }}</a-button
      >
    </template>
  </template>
</template>

<script lang="ts" setup>
  import { onMounted, ref } from 'vue';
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
  const active = ref<boolean>();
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

  // 未开启审核时，会话也只能由用户主动创建，切换标签不产生工单。
  async function startSession() {
    if (starting.value || !policy.value || policy.value.status) return;
    starting.value = true;
    try {
      const { data } = await queryPostOrder({
        source_id: '',
        text: '',
        export: policy.value.export ? 1 : 0,
      });
      if (data.code === 1200) active.value = true;
    } catch {
      failed.value = true;
    } finally {
      starting.value = false;
    }
  }
  onMounted(load);
</script>

<style scoped>
  .direct-query:not(:last-child) {
    margin-block-end: 20px;
  }
</style>
