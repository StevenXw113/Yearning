<template>
  <section class="ai-migration">
    <div class="migration-icon" aria-hidden="true"><SettingOutlined /></div>
    <div class="migration-content"
      ><h3>AI 配置已迁移</h3
      ><p
        >数据库 AI 助手统一使用 Provider
        与预算管理。请在新页面配置模型端点、隐私轨道、参考计价和每日预算。</p
      ><p class="migration-note">此处原有配置不再用于数据库 AI 助手。</p
      ><a-space wrap
        ><RouterLink to="/admin/review-engine/providers"
          ><a-button type="primary" size="small"
            >配置 AI Provider<ArrowRightOutlined /></a-button></RouterLink
        ><RouterLink to="/admin/review-engine/ai-budget"
          ><a-button size="small">管理 AI 预算</a-button></RouterLink
        ><RouterLink to="/assistant">打开数据库 AI 助手</RouterLink></a-space
      ></div
    >
  </section>
</template>
<script setup lang="ts">
  import { RouterLink } from 'vue-router';
  import { SettingOutlined, ArrowRightOutlined } from '@ant-design/icons-vue';
</script>
<style scoped>
  .ai-migration {
    display: flex;
    align-items: flex-start;
    gap: 13px;
    padding: 17px;
    border: 1px solid var(--ui-border);
    border-radius: 8px;
    background: var(--ui-surface-2);
  }
  .migration-icon {
    width: 34px;
    height: 34px;
    flex-shrink: 0;
    display: grid;
    place-items: center;
    border-radius: 8px;
    color: var(--ui-focus);
    background: var(--ui-accent-soft);
    font-size: 17px;
  }
  h3 {
    margin: 0 0 5px;
    font-size: 14px;
    font-weight: 600;
    color: var(--ui-text);
  }
  p {
    margin: 0 0 7px;
    max-width: 700px;
    font-size: 12px;
    line-height: 1.8;
    color: var(--ui-text-muted);
  }
  .migration-note {
    margin-bottom: 12px;
  }
  .migration-content :deep(.ant-space) {
    font-size: 12px;
  }
  @media (max-width: 600px) {
    .ai-migration {
      padding: 12px;
      gap: 10px;
    }
  }
</style>
