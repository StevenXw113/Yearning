<template>
  <div class="apply-page">
    <PageHeader :title="$t('order.apply.title')" :back="false" />
    <a-tabs v-if="ready" v-model:activeKey="activeKey" class="apply-tabs">
      <a-tab-pane v-if="canChange" key="change" force-render>
        <template #tab>
          {{ $t('order.change.tab')
          }}<span v-if="changeCount != null" class="source-count">{{
            changeCount
          }}</span>
        </template>
        <ListApp type="change" @loaded="changeCount = $event">
          <template #batch>
            <div v-if="activeKey === 'change'" class="project-action">
              <a-button type="primary" @click="$router.push('/apply/batch')">
                <template #icon><PlusOutlined /></template
                >{{ $t('common.batchOrder') }}
              </a-button>
            </div>
          </template>
        </ListApp>
      </a-tab-pane>
      <a-tab-pane key="query">
        <template #tab>
          {{ $t('order.apply.query.tab')
          }}<span v-if="queryCount != null" class="source-count">{{
            queryCount
          }}</span>
        </template>
        <QueryApp />
      </a-tab-pane>
    </a-tabs>
  </div>
</template>

<script setup lang="ts">
  import { computed, onMounted, ref } from 'vue';
  import { PlusOutlined } from '@ant-design/icons-vue';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import ListApp from '@/components/listApp/listApp.vue';
  import QueryApp from '@/components/listApp/queryApp.vue';
  import { useMenuStore } from '@/store';
  import { getAccess } from '@/apis/access';
  const canChange = ref(false),
    ready = ref(false);
  import { querySourceList } from '@/apis/source';

  const changeCount = ref<number>();
  const queryCount = ref<number>();
  const menuStore = useMenuStore();
  const activeKey = computed({
    get: () =>
      !canChange.value || menuStore.activeKey === 'query' ? 'query' : 'change',
    set: (val: string) => menuStore.CHANGE_ACTIVE_TABS(val),
  });

  onMounted(async () => {
    try {
      const { data } = await getAccess();
      canChange.value =
        data.code === 1200 &&
        (data.payload.admin || data.payload.roles.includes('developer'));
    } catch {
      canChange.value = false;
    } finally {
      ready.value = true;
    }
    try {
      const { data } = await querySourceList('count');
      if (data.code === 1200 && data.payload && !Array.isArray(data.payload))
        queryCount.value = data.payload.query;
    } catch {
      // 数量不可用时保留查询入口，不把加载失败显示为零。
      queryCount.value = undefined;
    }
  });
</script>

<style scoped>
  .apply-page :deep(.page-header) {
    margin-bottom: 8px;
  }
  .apply-page :deep(.page-header-main) {
    gap: 0;
  }
  .apply-tabs > :deep(.ant-tabs-nav) {
    margin-bottom: 20px;
  }
  .apply-tabs > :deep(.ant-tabs-nav .ant-tabs-tab) {
    padding: 12px 0;
    font-size: 15px;
  }
  .source-count {
    margin-inline-start: 6px;
    font-variant-numeric: tabular-nums;
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  .apply-tabs :deep(.ant-tabs-tab-active) .source-count {
    color: inherit;
  }
  .project-action {
    display: flex;
    align-items: center;
  }
  .project-action .ant-btn {
    height: 40px;
    flex-shrink: 0;
    font-weight: 500;
    padding-inline: 18px;
  }
  .project-action .ant-btn-primary {
    background: var(--ui-focus);
    color: var(--ui-surface);
  }
  .project-action .ant-btn-primary:hover {
    background: color-mix(in srgb, var(--ui-focus) 86%, var(--ui-text));
  }
  .project-action .ant-btn-primary:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: 2px;
  }
  .apply-tabs :deep(.ant-tabs-tabpane > .ant-row) {
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 12px;
    padding: 20px;
  }
  @container sources (max-width: 760px) {
    .project-action {
      width: 100%;
      justify-content: flex-end;
    }
    .project-action .ant-btn {
      height: 44px;
      padding-inline: 14px;
    }
  }
  @container sources (max-width: 350px) {
    .project-action .ant-btn {
      width: 100%;
    }
  }
</style>
