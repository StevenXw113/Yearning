<template>
  <PageHeader :title="$t('auto.title')">
    <template #extra
      ><a-button type="primary" @click="tasks?.newTask()"
        ><template #icon><PlusOutlined /></template
        >{{ $t('auto.create') }}</a-button
      ></template
    >
  </PageHeader>
  <AutotaskTable ref="tasks" />
</template>
<script setup lang="ts">
  import { ref } from 'vue';
  import { PlusOutlined } from '@ant-design/icons-vue';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import AutotaskTable from './autotaskTable.vue';
  const tasks = ref<InstanceType<typeof AutotaskTable>>();
</script>
