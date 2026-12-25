<template>
  <a-space wrap>
    <RouterLink to="/admin/review-engine/providers"
      ><a-button type="primary">配置 AI Provider</a-button></RouterLink
    >
    <RouterLink to="/admin/review-engine/ai-budget"
      ><a-button>管理 AI 预算</a-button></RouterLink
    >
  </a-space>
</template>
<script setup lang="ts">
  import { RouterLink } from 'vue-router';
</script>
