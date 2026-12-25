<template>
  <a-card size="small" title="混合变更 · 拆单预览">
    <p
      >按原顺序生成
      {{ parts.length }}
      条明细，逐条检测和审批，不会自动提交。若后续语句依赖尚未创建的对象，请分期提单。</p
    >
    <ol
      ><li v-for="(part, i) in parts" :key="i"
        ><strong>{{ part.change_operation }}</strong> ·
        {{ i ? `依赖第 ${i} 条` : '首先执行' }}<pre>{{ part.sql }}</pre>
      </li></ol
    >
    <a-space
      ><a-button @click="$emit('cancel')">返回修改</a-button
      ><a-button type="primary" @click="$emit('confirm')"
        >确认拆分</a-button
      ></a-space
    >
  </a-card>
</template>
<script setup lang="ts">
  import type { SplitPart } from '@/apis/orderPostApis';
  defineProps<{ parts: SplitPart[] }>();
  defineEmits(['cancel', 'confirm']);
</script>
<style scoped>
  ol {
    max-height: 320px;
    overflow: auto;
  }
  pre {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    margin: 4px 0 12px;
  }
</style>
