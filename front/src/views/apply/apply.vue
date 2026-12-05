<template>
  <div>
    <PageHeader
      :title="$t('order.apply.title')"
      :sub-title="$t('common.apply.pickSource')"
      :back="false"
    >
      <template #extra
        ><a-button
          @click="
            $router.push({ path: '/apply/batch', query: { type: activeKey } })
          "
          ><template #icon><PlusOutlined /></template
          >{{ $t('common.batchOrder') }}</a-button
        ></template
      >
    </PageHeader>
    <section
      class="available-sources"
      :aria-label="$t('common.apply.available')"
      ><div
        ><span>{{ $t('order.apply.dml.desc') }}</span
        ><strong>{{ count.dml }}</strong></div
      ><div
        ><span>{{ $t('order.apply.ddl.desc') }}</span
        ><strong>{{ count.ddl }}</strong></div
      ><div
        ><span>{{ $t('order.apply.query.desc') }}</span
        ><strong>{{ count.query }}</strong></div
      ></section
    >
    <a-card size="small">
      <a-tabs v-model:activeKey="activeKey">
        <template v-for="i in tags" :key="i.key">
          <a-tab-pane :tab="i.title">
            <ListApp :id="i.id" :type="i.key"></ListApp>
          </a-tab-pane>
        </template>
        <a-tab-pane key="query" :tab="$t('order.apply.query.tab')">
          <QueryApp></QueryApp>
        </a-tab-pane>
      </a-tabs>
    </a-card>
  </div>
</template>

<script setup lang="ts">
  import { computed, onMounted, ref } from 'vue';
  import { PlusOutlined } from '@ant-design/icons-vue';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import ListApp from '@/components/listApp/listApp.vue';
  import QueryApp from '@/components/listApp/queryApp.vue';
  import { useI18n } from 'vue-i18n';
  import { useMenuStore } from '@/store';
  import { querySourceList, IKindCount } from '@/apis/source';

  const { t } = useI18n();

  const menuStore = useMenuStore();

  const activeKey = computed({
    get() {
      return menuStore.activeKey;
    },
    set(val: string) {
      menuStore.CHANGE_ACTIVE_TABS(val);
    },
  });

  const count = ref<IKindCount>({
    dml: 0,
    ddl: 0,
    query: 0,
  });

  const tags = [
    { title: t('order.apply.dml.tab'), key: 'dml', id: 1 },
    { title: t('order.apply.ddl.tab'), key: 'ddl', id: 0 },
  ];

  onMounted(async () => {
    const { data } = await querySourceList('count');
    count.value = data.payload as IKindCount;
  });
</script>

<style scoped>
  .available-sources {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 16px;
    margin-bottom: 24px;
  }
  .available-sources > div {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 20px;
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 10px;
  }
  .available-sources span {
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  .available-sources strong {
    color: var(--ui-text);
    font-size: 26px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  @media (max-width: 767px) {
    .available-sources {
      gap: 8px;
    }
    .available-sources > div {
      flex-direction: column;
      align-items: flex-start;
      padding: 14px 12px;
      gap: 6px;
    }
    .available-sources span {
      font-size: 12px;
    }
  }
</style>
