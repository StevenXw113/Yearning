<template>
  <a-modal v-model:open="is_open" :title="$t(delay.stopOnly ? 'order.terminate' : 'order.delay')">
    <p v-if="delay.stopOnly">确认请求终止工单 {{ delay.work_id }}？已执行的操作不会回滚。</p>
    <a-date-picker v-else show-time :disabled-date="disabledDate" @ok="delayTime" />
    <template #footer>
      <a-button type="danger" @click="killSchedule">
        {{ $t('order.terminate') }}
      </a-button>
      <a-button v-if="!delay.stopOnly" type="primary" @click="changeDelayTime">
        {{ $t('order.change') }}
      </a-button>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
  import { scheduledChange } from '@/apis/orderPostApis';
  import CommonMixins from '@/mixins/common';
  import dayjs, { Dayjs } from 'dayjs';
  import { reactive } from 'vue';

  const { is_open, turnState } = CommonMixins();

  const delay = reactive({
    time: '',
    stopOnly: false,
    work_id: '',
  });

  const delayTime = (date: Dayjs) => {
    delay.time = date.format('YYYY-MM-DD HH:mm');
  };

  const disabledDate = (current: Dayjs) => {
    // Can not select days before today and today
    return current.add(1, 'day') < dayjs().endOf('day');
  };

  const killSchedule = () => {
    scheduledChange(delay.work_id, 'kill');
    turnState();
  };

  const changeDelayTime = () => {
    scheduledChange(delay.work_id, delay.time);
    turnState();
  };

  const openSchedule = (work_id: string, stopOnly = false) => {
    delay.stopOnly = stopOnly;
    turnState();
    delay.work_id = work_id;
  };

  defineExpose({
    openSchedule,
  });
</script>

<style scoped></style>
