<template>
  <a-button v-if="action" size="small" danger @click="open">
    {{ t(`order.${action}`) }}
  </a-button>
  <a-modal
    v-if="selected"
    :open="true"
    :title="t(`order.${selected}`)"
    :closable="!busy"
    :mask-closable="!busy"
    :keyboard="!busy"
    @cancel="close"
  >
    <p>{{ t(`order.${selected}.confirm`, { id: order.work_id }) }}</p>
    <a-date-picker
      v-if="selected === 'delay'"
      v-model:value="time"
      :show-time="{ format: 'HH:mm' }"
      format="YYYY-MM-DD HH:mm"
      :disabled="busy"
    />
    <template #footer>
      <a-button :disabled="busy" @click="close">{{
        t('common.cancel')
      }}</a-button>
      <a-button danger :loading="busy" @click="submit(true)">
        {{ t(selected === 'delay' ? 'order.terminate' : `order.${selected}`) }}
      </a-button>
      <a-button
        v-if="selected === 'delay'"
        type="primary"
        :disabled="busy || !time"
        @click="submit(false)"
      >
        {{ t('order.change') }}
      </a-button>
    </template>
  </a-modal>
</template>

<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { Dayjs } from 'dayjs';
  import { OrderState, type OrderTableData } from '@/types';
  import { cancelExecution, scheduledChange } from '@/apis/orderPostApis';

  const props = defineProps<{ order: OrderTableData }>();
  const emit = defineEmits<{ changed: [] }>();
  const { t } = useI18n();
  const busy = ref(false);
  const time = ref<Dayjs>();
  const action = computed(() => {
    const row = props.order;
    const state = row.queue_state || '';
    if (row.status === OrderState.PROCESS) {
      return !state || state === 'running' ? 'terminate' : undefined;
    }
    if (row.status !== OrderState.WAIT) return undefined;
    if (['queued', 'sequenced', 'claimed', 'blocked'].includes(state)) {
      return row.queue_after ? 'cancelSchedule' : 'cancelQueue';
    }
    if (
      !state &&
      !row.test_exempt &&
      !row.production_approver &&
      !row.needs_dba_input &&
      /^\d{4}-\d{2}-\d{2} /.test(row.delay)
    )
      return 'delay';
    return undefined;
  });
  const selected = ref<typeof action.value>();
  function open() {
    selected.value = action.value;
    time.value = undefined;
  }
  function close() {
    if (!busy.value) selected.value = undefined;
  }
  watch(action, () => {
    selected.value = undefined;
  });
  async function submit(cancel: boolean) {
    const mode = selected.value;
    if (busy.value || !mode || mode !== action.value) return;
    const { work_id: id } = props.order;
    busy.value = true;
    try {
      let response;
      if (cancel) {
        response = await cancelExecution(
          id,
          mode === 'cancelQueue' || mode === 'cancelSchedule',
        );
      } else {
        if (!time.value || mode !== 'delay') return;
        response = await scheduledChange(
          id,
          time.value.format('YYYY-MM-DD HH:mm'),
        );
      }
      const { data } = response;
      if (data.code !== 1200) return;
      selected.value = undefined;
      emit('changed');
    } catch {
      // The request interceptor displays network failures. Keep the dialog open.
    } finally {
      busy.value = false;
    }
  }
</script>
