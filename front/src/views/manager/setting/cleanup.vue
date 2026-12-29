<template>
  <p>{{ t('setting.cleanup.hint') }}</p>
  <div
    v-for="key in rows"
    :key="key"
    class="cleanup-row"
    role="group"
    :aria-label="t('setting.data.clear.' + key)"
  >
    <span>{{ t('setting.data.clear.' + key) }}</span>
    <div v-if="compact" class="compact-dates">
      <label
        v-for="(label, index) in ['setting.start', 'setting.end']"
        :key="label"
        >{{ t(label) }}
        <input
          type="datetime-local"
          :disabled="!!busy"
          :value="ranges[key]?.[index]"
          @input="
            setDate(key, index, ($event.target as HTMLInputElement).value)
          "
        />
      </label>
    </div>
    <a-button
      v-if="compact"
      class="month"
      size="small"
      :disabled="!!busy"
      @click="ranges[key] = month()"
      >{{ t('setting.month') }}</a-button
    >
    <a-range-picker
      v-else
      :aria-label="t('setting.data.clear.' + key)"
      value-format="YYYY-MM-DDTHH:mm"
      v-model:value="ranges[key]"
      :disabled="!!busy"
      show-time
      format="YYYY/MM/DD HH:mm"
      :presets="presets"
      :placeholder="[t('setting.start'), t('setting.end')]"
    />
    <a-popconfirm
      placement="topRight"
      :overlay-style="{ maxWidth: 'min(340px, 90vw)' }"
      :title="
        t('setting.data.clear.tips', {
          kind: t('setting.data.clear.' + key),
          range: dates(key).join(' – '),
          summary: previewText(key),
        })
      "
      :ok-text="t('common.delete')"
      :cancel-text="t('common.cancel')"
      :ok-button-props="{ danger: true, disabled: !canDelete(key) }"
      @open-change="preview(key, $event)"
      :disabled="!ready(key)"
      @confirm="remove(key)"
    >
      <a-button
        danger
        :disabled="!ready(key)"
        :loading="busy === key"
        :aria-label="t('common.delete') + ' ' + t('setting.data.clear.' + key)"
        >{{ t('common.delete') }}</a-button
      >
    </a-popconfirm>
  </div>
</template>
<script setup lang="ts">
  import { computed, reactive, ref } from 'vue';
  import { useI18n } from 'vue-i18n';
  import dayjs from 'dayjs';
  import { useMediaQuery } from '@vueuse/core';
  import { message } from 'ant-design-vue';
  import {
    type CleanupCounts,
    deleteOrderRecords,
    previewOrderCleanup,
  } from '@/apis/setting';
  const { t } = useI18n();
  const compact = useMediaQuery('(max-width: 767px)');
  const rows = ['order', 'query'] as const;
  type Kind = (typeof rows)[number];
  const ranges = reactive<Record<Kind, [string, string] | undefined>>({
    order: undefined,
    query: undefined,
  });
  const busy = ref('');
  const presets = computed(() => [
    {
      label: t('setting.month'),
      value: [dayjs().startOf('month'), dayjs().endOf('month')],
    },
  ]);
  function month(): [string, string] {
    const [start, end] = presets.value[0].value;
    return [start.format('YYYY-MM-DDTHH:mm'), end.format('YYYY-MM-DDTHH:mm')];
  }
  function setDate(key: Kind, index: number, value: string) {
    ranges[key] ??= ['', ''];
    ranges[key][index] = value;
  }
  const dates = (key: Kind) =>
    ranges[key]?.map((date) => date?.replace('T', ' ')) || [];
  function ready(key: Kind) {
    const range = ranges[key];
    return (
      !busy.value &&
      !!range &&
      range.length === 2 &&
      range.every((d) => !!d && dayjs(d).isValid()) &&
      range[0] <= range[1]
    );
  }
  const check = ref<{
    key: Kind;
    range: string;
    counts?: CleanupCounts;
    failed?: boolean;
  }>();
  function currentCheck(key: Kind) {
    const item = check.value;
    return item?.key === key && item.range === dates(key).join()
      ? item
      : undefined;
  }
  const canDelete = (key: Kind) => !!currentCheck(key)?.counts?.matched;
  function previewText(key: Kind) {
    const item = currentCheck(key);
    if (item?.failed) return t('setting.cleanup.failed');
    if (!item?.counts) return t('setting.cleanup.checking');
    return t('setting.cleanup.preview', { ...item.counts });
  }
  async function preview(key: Kind, open: boolean) {
    if (!open) {
      if (check.value?.key === key) check.value = undefined;
      return;
    }
    if (!ready(key)) return;
    check.value = { key, range: dates(key).join() };
    const item = check.value;
    try {
      const { data } = await previewOrderCleanup({
        date: dates(key),
        tp: key === 'query',
      });
      if (data.code === 1200 && data.payload) item.counts = data.payload;
      else item.failed = true;
    } catch {
      item.failed = true;
    }
  }
  async function remove(key: Kind) {
    if (!ready(key) || !canDelete(key)) return;
    busy.value = key;
    try {
      const { data } = await deleteOrderRecords({
        date: dates(key),
        tp: key === 'query',
      });
      if (data.code === 1200) {
        ranges[key] = undefined;
        message.success(t('setting.cleanup.result', { ...data.payload }));
      }
    } catch {
      /* Global request feedback. */
    } finally {
      busy.value = '';
    }
  }
</script>
<style scoped>
  p {
    margin: 0 0 16px;
    color: var(--ui-text-muted);
  }
  .cleanup-row {
    display: grid;
    grid-template-columns: minmax(104px, auto) minmax(0, 440px) auto;
    align-items: center;
    gap: 12px;
    justify-content: start;
    margin-top: 12px;
  }
  .compact-dates {
    display: grid;
    gap: 8px;
    grid-column: 1/-1;
    min-width: 0;
  }
  .compact-dates label {
    display: grid;
    gap: 4px;
    min-width: 0;
    font-size: 13px;
    color: var(--ui-text-muted);
  }
  .compact-dates input {
    min-width: 0;
    width: 100%;
    box-sizing: border-box;
    color: var(--ui-text);
    background: var(--ui-surface);
    padding: 6px 8px;
    border: 1px solid var(--ui-control-border);
    border-radius: 6px;
    font: inherit;
    min-height: 40px;
  }
  .month {
    justify-self: start;
  }
  @container editor (max-width: 720px) {
    .cleanup-row {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    .cleanup-row > span {
      grid-column: 1/-1;
    }
  }
</style>
