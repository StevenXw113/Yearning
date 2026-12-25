<template>
  <PageHeader title="流程管理"></PageHeader>
  <a-card>
    <FlowTable></FlowTable>
  </a-card>
</template>

<script lang="ts" setup>
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import FlowTable from './flowTable.vue';
</script>
