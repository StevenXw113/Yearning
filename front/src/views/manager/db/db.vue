<template>
  <PageHeader
    :title="$t('menu.manage.source')"
    :sub-title="$t('common.db.sub')"
    :back="false"
  >
    <template #extra
      ><a-button type="primary" @click="createOpen = true"
        ><template #icon><PlusOutlined /></template>{{ $t('common.new')
        }}{{ $t('menu.manage.source') }}</a-button
      ></template
    >
  </PageHeader>
  <DBTable ref="dbTable" />
  <a-drawer
    v-model:open="createOpen"
    :title="$t('common.new') + ' ' + $t('menu.manage.source')"
    :width="560"
    :force-render="true"
  >
    <p class="source-form-intro">{{ $t('db.create.hint') }}</p>
    <DBForm @created="onCreated" />
  </a-drawer>
</template>
<script lang="ts" setup>
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { PlusOutlined } from '@ant-design/icons-vue';
  import { updateUserPrincipal } from '@/apis/user';
  import { onMounted, ref } from 'vue';
  import DBForm from './dbForm.vue';
  import DBTable from './dbTable.vue';
  import { useCommonStore } from '@/store';
  import { queryIDCList } from '@/apis/source';
  const createOpen = ref(false);
  const dbTable = ref<InstanceType<typeof DBTable>>();
  const commonStore = useCommonStore();
  const onCreated = () => {
    createOpen.value = false;
    dbTable.value?.refresh();
  };
  onMounted(async () => {
    const [environments, principals] = await Promise.all([
      queryIDCList(),
      updateUserPrincipal(),
    ]);
    commonStore.GET_IDC(environments.data.payload);
    commonStore.DB_SET_PRINCIPAL(principals.data.payload);
    commonStore.GET_FLOWS();
  });
</script>
<style scoped>
  .source-form-intro {
    color: var(--ui-text-muted);
    line-height: 1.7;
    margin: 0 0 24px;
  }
</style>
