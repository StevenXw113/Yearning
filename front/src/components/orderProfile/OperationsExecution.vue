<template>
  <a-space v-if="!expired">
    <a-popconfirm
      :title="`确认立即执行${target}？${batch ? '按顺序执行，失败即停。' : ''}`"
      placement="bottomLeft"
      @confirm="executeNow"
    >
      <a-button type="primary" :loading="busy">立即执行</a-button>
    </a-popconfirm>
    <a-button :disabled="busy" @click="openSchedule">定时执行</a-button>
  </a-space>
  <a-modal
    v-model:open="open"
    :title="`定时执行 · ${target}`"
    ok-text="确认定时执行"
    cancel-text="取消"
    :ok-button-props="{ disabled: !valid || busy }"
    @ok="schedule"
  >
    <p>请选择当前时间之后、{{ deadline }} 之前的时间（本地时间）。</p>
    <a-date-picker
      v-model:value="selected"
      :show-time="{ format: 'HH:mm' }"
      format="YYYY-MM-DD HH:mm"
      :disabled-date="outsideWindow"
      placeholder="选择执行日期和时间"
      style="width: 100%"
    />
    <p v-if="selected && !valid" role="alert" class="invalid">执行时间不在审批有效期内，请重新选择。</p>
    <p v-else-if="batch">到点后按明细顺序执行，失败即停。每条明细派发时都必须仍在审批有效期内。</p>
  </a-modal>
</template>

<script setup lang="ts">
  import { computed, ref } from 'vue';
  import { useNow, useIntervalFn } from '@vueuse/core';
  import dayjs, { type Dayjs } from 'dayjs';

  const props = defineProps<{
    target: string;
    until: number;
    busy: boolean;
    batch?: boolean;
  }>();
  const emit = defineEmits<{ execute: [delay?: string] }>();
  const open = ref(false);
  const selected = ref<Dayjs>();
  const now = useNow({ scheduler: (tick) => useIntervalFn(tick, 1000) });
  const end = computed(() => dayjs.unix(props.until));
  const deadline = computed(() => end.value.format('YYYY-MM-DD HH:mm:ss'));
  const expired = computed(() => !(props.until * 1000 > now.value.getTime()));
  const outsideWindow = (date: Dayjs) =>
    date.isBefore(now.value, 'day') || date.isAfter(end.value, 'day');
  const minute = computed(() => selected.value?.startOf('minute'));
  const valid = computed(() =>
    minute.value?.isAfter(now.value) && minute.value.isBefore(end.value),
  );
  const executeNow = () => {
    if (!props.busy && !expired.value) emit('execute');
  };
  const openSchedule = () => {
    selected.value = undefined;
    open.value = true;
  };
  const schedule = () => {
    if (props.busy || !valid.value || !minute.value) return;
    open.value = false;
    emit('execute', minute.value.toISOString());
  };
</script>

<style scoped>
  .invalid { color: var(--ant-color-error, #cf1322); }
</style>
