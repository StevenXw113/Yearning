<template>
  <a-page-header
    class="page-header"
    :title="props.title"
    :ghost="false"
    @back="() => $router.go(-1)"
  >
    <span class="page-header-subtitle">{{ props.subTitle }}</span>
  </a-page-header>
</template>

<script lang="ts" setup>
  const props = defineProps<{
    title: string;
    subTitle: string;
  }>();
</script>

<style scoped>
  .page-header {
    margin-bottom: var(--ui-space-3);
  }
  .page-header-subtitle {
    color: var(--ui-text-muted);
    font-size: 12px;
  }
</style>
