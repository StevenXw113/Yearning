<template>
  <a-tag :color="desc.color">
    <template #icon>
      <component :is="desc.icon" :spin="desc.color === '#408B9B'"></component>
    </template>
    {{ desc.title }}
  </a-tag>
</template>

<script setup lang="ts">
  import { computed } from 'vue';
  import { StateUsage } from '@/lib';
  import { useI18n } from 'vue-i18n';
  import { OrderState } from '@/types';

  const props = defineProps<{
    state: number;
    needsDbaInput?: boolean;
    sqlReady?: boolean;
  }>();

  const { t } = useI18n();
  const desc = computed(() => {
    const state = StateUsage(props.state);
    if (
      props.state === OrderState.WAIT &&
      props.needsDbaInput &&
      !props.sqlReady
    ) {
      return { ...state, title: t('order.example.waiting') };
    }
    return state;
  });
</script>
