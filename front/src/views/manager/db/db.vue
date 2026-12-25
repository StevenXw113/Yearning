<template>
  <PageHeader :title="$t('menu.manage.source')" :back="false">
    <template #extra
      ><a-button v-if="access?.admin" type="primary" @click="createOpen = true"
        ><template #icon><PlusOutlined /></template>{{ $t('common.new')
        }}{{ $t('menu.manage.source') }}</a-button
      ></template
    >
  </PageHeader>
  <DBTable :access="access" ref="dbTable" />
  <a-drawer
    v-model:open="createOpen"
    :title="$t('common.new') + ' ' + $t('menu.manage.source')"
    :width="560"
    :force-render="true"
  >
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
  import { getAccess, type Access } from '@/apis/access';
  const access = ref<Access>();
  const createOpen = ref(false);
  const dbTable = ref<InstanceType<typeof DBTable>>();
  const commonStore = useCommonStore();
  const onCreated = () => {
    createOpen.value = false;
    dbTable.value?.refresh();
  };
  onMounted(async () => {
    access.value = (await getAccess()).data.payload;
    const [environments, principals] = await Promise.all([
      queryIDCList(),
      updateUserPrincipal(),
    ]);
    commonStore.GET_IDC(environments.data.payload);
    commonStore.DB_SET_PRINCIPAL(principals.data.payload);
    commonStore.GET_FLOWS();
  });
</script>
