<template>
  <PageHeader :title="title.title" />
  <a-card class="record-view">
    <div v-if="showTrend" ref="trend" class="record-trend"></div>

    <a-tabs v-model:activeKey="current" size="small">
      <a-tab-pane key="order" :tab="$t('common.order')"
        ><RecordOrder
      /></a-tab-pane>
      <a-tab-pane key="query" :tab="$t('common.query')"
        ><RecordQuery
      /></a-tab-pane>
      <a-tab-pane key="archive" :tab="$t('record.archive.tab')"
        ><RecordArchive
      /></a-tab-pane>
    </a-tabs>
  </a-card>

  <a-back-top />
</template>

<script lang="ts" setup>
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { getRecordAxis } from '@/apis/record';
  import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue';
  import dayjs from 'dayjs';
  import { useI18n } from 'vue-i18n';
  import RecordOrder from './order.vue';
  import RecordQuery from './query.vue';
  import RecordArchive from './archive.vue';

  const { t } = useI18n();
  const title = {
    title: t('record.title'),
  };

  const current = ref<string>('order');

  const showTrend = ref(false);
  const trend = ref<HTMLDivElement>();
  let chart: import('@antv/g2').Chart | undefined;

  onMounted(async () => {
    try {
      const { data } = await getRecordAxis();
      if (data.code !== 1200 || !Array.isArray(data.payload)) return;
      const rows = data.payload
        .filter(
          (row) =>
            row &&
            (row.type === '0' || row.type === '1') &&
            Number.isSafeInteger(row.count) &&
            row.count > 0 &&
            dayjs(row.time).format('YYYY-MM-DD') === row.time,
        )
        .map(({ time, type, count }) => ({
          time,
          type: type === '0' ? 'DDL' : 'DML',
          count,
        }))
        .sort((a, b) => a.time.localeCompare(b.time));
      if (!rows.length) return;

      const { Chart } = await import('@antv/g2');
      showTrend.value = true;
      await nextTick();
      if (!trend.value) return;
      chart = new Chart({ container: trend.value, autoFit: true });
      chart.data(rows);
      chart.scale('y', { nice: true, domainMin: 0 });
      chart.axis('y', { title: false });
      chart.axis('x', { title: false });
      chart
        .line()
        .encode('x', 'time')
        .encode('y', 'count')
        .encode('color', 'type');
      chart
        .point()
        .encode('x', 'time')
        .encode('y', 'count')
        .encode('color', 'type')
        .tooltip(false);
      chart.interaction('tooltip', { shared: true });
      await chart.render();
    } catch {
      // The trend is optional; the audit tabs must remain usable on failure.
      showTrend.value = false;
      chart?.destroy();
      chart = undefined;
    }
  });

  onBeforeUnmount(() => {
    chart?.destroy();
    chart = undefined;
  });
</script>

<style scoped>
  .record-trend {
    height: 200px;
    margin-bottom: 16px;
  }
  .record-view :deep(.order-panel),
  .record-view :deep(.query-requests) {
    border: 0;
    box-shadow: none;
  }
  .record-view :deep(.order-panel > .ant-card-body),
  .record-view :deep(.query-requests > .ant-card-body) {
    padding: 0;
  }
  .record-view :deep(.order-filters) {
    padding: 0 0 16px;
  }
  .record-view :deep(.archive-list .ant-space-item) {
    max-width: 100%;
  }
</style>
