<template>
  <PageHeader :title="$t('menu.manage.policy')"></PageHeader>
  <a-card>
    <RuleTable></RuleTable>
  </a-card>
</template>

<script lang="ts" setup>
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import RuleTable from './policyTable.vue';
</script>
