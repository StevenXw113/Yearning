<template>
  <div class="actions">
    <a-button type="primary" html-type="submit"
      ><template #icon><SearchOutlined /></template
      >{{ t('common.search') }}</a-button
    >
    <a-button @click="emit('reset')">{{ t('common.reset') }}</a-button>
    <a-button
      type="link"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
    >
      {{ t(expanded ? 'common.pick' : 'common.moreFilters')
      }}{{ extraCount ? ` (${extraCount})` : '' }}
      <UpOutlined v-if="expanded" /><DownOutlined v-else />
    </a-button>
  </div>
</template>
<script lang="ts" setup>
  import { useI18n } from 'vue-i18n';
  import {
    DownOutlined,
    SearchOutlined,
    UpOutlined,
  } from '@ant-design/icons-vue';
  const { t } = useI18n();
  const expanded = defineModel<boolean>('expanded', { required: true });
  defineProps<{ extraCount: number }>();
  const emit = defineEmits<{ reset: [] }>();
</script>
<style scoped>
  .actions {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .actions .ant-btn-link {
    padding-inline: 8px;
    color: var(--ui-focus);
  }
  .actions .ant-btn-link:hover {
    background: var(--ui-accent-soft);
  }
  .actions .ant-btn-link :deep(.anticon) {
    font-size: 12px;
    margin-inline-start: 6px;
  }
  @container (max-width:1260px) {
    .actions .ant-btn {
      padding-inline: 10px;
    }
    .actions .ant-btn-link {
      padding-inline: 4px;
    }
  }
  @container (max-width:490px) {
    .actions {
      gap: 4px;
    }
    .actions .ant-btn {
      padding-inline: 8px;
    }
  }
</style>
