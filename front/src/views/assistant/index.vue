<template>
  <section class="assistant-page">
    <div v-if="assistantIsAdmin" class="assistant-page-tools"
      ><RouterLink to="/admin/review-engine/providers">Provider 配置</RouterLink
      ><RouterLink to="/admin/review-engine/ai-budget">AI 预算</RouterLink></div
    >
    <div class="assistant-shell"><Assistant /></div>
  </section>
</template>
<script setup lang="ts">
  import { RouterLink } from 'vue-router';
  import { assistantIsAdmin } from '@/apis/assistant';
  import Assistant from '@/components/assistant/assistant.vue';
</script>
<style scoped>
  .assistant-page {
    width: 100%;
    max-width: 1060px;
    margin: 0 auto;
  }
  .assistant-page-tools {
    display: flex;
    justify-content: flex-end;
    gap: 16px;
    margin-bottom: 9px;
    font-size: 12px;
  }
  .assistant-shell {
    height: calc(100dvh - 170px);
    min-height: 520px;
    max-height: 1000px;
    border: 1px solid var(--ui-border);
    border-radius: 12px;
    overflow: hidden;
    background: var(--ui-surface);
    box-shadow: var(--ui-shadow);
  }
  @media (max-width: 767px) {
    .assistant-shell {
      height: calc(100dvh - 140px);
      min-height: 480px;
    }
  }
</style>
