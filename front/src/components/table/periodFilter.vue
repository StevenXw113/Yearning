<template>
  <div class="period">
    <span v-if="!narrow">{{ t('order.mine.submitted') }}</span>
    <a-range-picker
      v-if="!narrow"
      v-model:value="picker"
      :presets="presets"
      :show-time="{ format: 'HH:mm' }"
      format="YYYY-MM-DD HH:mm"
      value-format="YYYY-MM-DD HH:mm"
      :placeholder="[t('order.mine.from'), t('order.mine.to')]"
    />
    <div v-else class="dates">
      <label
        v-for="(key, index) in ['order.mine.from', 'order.mine.to']"
        :key="key"
        >{{ t(key)
        }}<input
          type="datetime-local"
          :aria-label="t(key)"
          :value="picker?.[index]?.toString().replace(' ', 'T')"
          :required="Boolean(picker?.[1 - index])"
          :min="
            index === 1 ? picker?.[0]?.toString().replace(' ', 'T') : undefined
          "
          @input="setDate(index, ($event.target as HTMLInputElement).value)"
      /></label>
    </div>
  </div>
</template>
<script setup lang="ts">
  import { computed } from 'vue';
  import dayjs from 'dayjs';
  import { useI18n } from 'vue-i18n';
  import type { OrderExpr } from '@/apis/orderPostApis';
  const { t } = useI18n();
  defineProps<{ narrow: boolean }>();
  const picker = defineModel<OrderExpr['picker']>();
  const presets = computed(() => [
    {
      label: t('order.mine.week'),
      value: [dayjs().subtract(6, 'day').startOf('day'), dayjs().endOf('day')],
    },
    {
      label: t('order.mine.thisWeek'),
      value: [dayjs().startOf('week'), dayjs().endOf('week')],
    },
    {
      label: t('order.mine.month'),
      value: [dayjs().startOf('month'), dayjs().endOf('month')],
    },
  ]);
  const setDate = (index: number, value: string) => {
    const pair = (picker.value || ['', '']).map(String);
    pair[index] = value.replace('T', ' ');
    picker.value = pair.some(Boolean) ? pair : undefined;
  };
</script>
<style scoped>
  .period,
  .dates label {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
    color: var(--ui-text-muted);
    font-weight: 500;
  }
  .dates {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
    gap: 8px;
  }
  .dates input {
    width: 100%;
    min-width: 0;
    height: 40px;
    background: var(--ui-surface);
    color: var(--ui-text);
    border: 1px solid var(--ui-control-border);
    border-radius: var(--ui-radius);
    padding-inline: 8px;
    font: inherit;
  }
</style>
