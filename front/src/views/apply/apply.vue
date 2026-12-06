<template>
  <div>
    <PageHeader :title="$t('order.apply.title')" :back="false">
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
    <a-card size="small">
      <a-tabs v-model:activeKey="activeKey">
        <template v-for="i in tags" :key="i.key">
          <a-tab-pane :tab="`${i.title} (${count[i.key]})`">
            <ListApp :id="i.id" :type="i.key"></ListApp>
          </a-tab-pane>
        </template>
        <a-tab-pane
          key="query"
          :tab="`${$t('order.apply.query.tab')} (${count.query})`"
        >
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
    { title: t('order.apply.dml.tab'), key: 'dml' as const, id: 1 },
    { title: t('order.apply.ddl.tab'), key: 'ddl' as const, id: 0 },
  ];

  onMounted(async () => {
    const { data } = await querySourceList('count');
    count.value = data.payload as IKindCount;
  });
</script>
