<template>
  <section class="activity-trend" :aria-label="t('common.home.trend')">
    <div v-if="!days.length" class="trend-empty" role="status">
      {{ t('common.home.noTrend') }}
    </div>
    <template v-else>
      <div class="trend-legend">
        <span><i class="order-key" />{{ t('common.home.changeOrders') }}</span>
        <span><i class="query-key" />{{ t('common.home.queryOrders') }}</span>
      </div>
      <div class="trend-plot" aria-hidden="true">
        <div class="trend-axis">
          <span v-for="tick in ticks" :key="tick">{{ format(tick) }}</span>
        </div>
        <div class="trend-chart">
          <div class="trend-grid"><i v-for="line in 5" :key="line" /></div>
          <div class="trend-columns">
            <div v-for="day in days" :key="day.date" class="trend-day">
              <div class="trend-bars">
                <span
                  class="order-bar"
                  :style="{ transform: `scaleY(${day.total_order / maximum})` }"
                />
                <span
                  class="query-bar"
                  :style="{ transform: `scaleY(${day.total_query / maximum})` }"
                />
              </div>
              <span class="trend-date">{{ day.date.slice(5) }}</span>
            </div>
          </div>
        </div>
      </div>
      <details class="trend-details">
        <summary>{{ t('common.home.dailyDetails') }}</summary>
        <table>
          <caption class="sr-only">{{ t('common.home.trend') }}</caption>
          <thead
            ><tr
              ><th scope="col">{{ t('common.home.date') }}</th
              ><th scope="col">{{ t('common.home.changeOrders') }}</th
              ><th scope="col">{{ t('common.home.queryOrders') }}</th></tr
            ></thead
          >
          <tbody
            ><tr v-for="day in days" :key="day.date"
              ><th scope="row">{{ day.date }}</th
              ><td>{{ format(day.total_order) }}</td
              ><td>{{ format(day.total_query) }}</td></tr
            ></tbody
          >
        </table>
      </details>
    </template>
  </section>
</template>

<script setup lang="ts">
  import { computed } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { DailyActivity } from '@/apis/dash';

  const props = defineProps<{ activity: DailyActivity[] }>();
  const { t, locale } = useI18n();
  const count = (value: number) =>
    Number.isFinite(value) ? Math.max(0, value) : 0;
  const days = computed(() =>
    props.activity
      .map((day) => ({
        date: day.date,
        total_order: count(day.total_order),
        total_query: count(day.total_query),
      }))
      .sort((a, b) => a.date.localeCompare(b.date))
      .slice(-7),
  );
  const maximum = computed(() =>
    Math.max(
      4,
      Math.ceil(
        Math.max(
          0,
          ...days.value.flatMap((day) => [day.total_order, day.total_query]),
        ) / 4,
      ) * 4,
    ),
  );
  const ticks = computed(() =>
    Array.from({ length: 5 }, (_, i) => (maximum.value * (4 - i)) / 4),
  );
  const format = (value: number) =>
    new Intl.NumberFormat(locale.value.replace('_', '-')).format(value);
</script>

<style scoped>
  .activity-trend {
    min-width: 0;
  }
  .trend-legend {
    display: flex;
    flex-wrap: wrap;
    gap: 20px;
    margin-bottom: 24px;
    color: var(--ui-text-muted);
  }
  .trend-legend span {
    display: inline-flex;
    align-items: center;
    gap: 8px;
  }
  .trend-legend i {
    width: 10px;
    height: 10px;
    border-radius: 2px;
  }
  .order-key,
  .order-bar {
    background: var(--ui-focus);
  }
  .query-key,
  .query-bar {
    background: var(--ui-chart-secondary);
    border: 1px dashed var(--ui-text-muted);
    box-sizing: border-box;
  }
  .trend-plot {
    display: flex;
    gap: 12px;
    height: 210px;
  }
  .trend-axis {
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    height: 180px;
    min-width: 28px;
    text-align: right;
    color: var(--ui-text-muted);
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }
  .trend-axis span {
    line-height: 1;
    transform: translateY(-50%);
  }
  .trend-chart {
    position: relative;
    flex: 1;
    min-width: 0;
  }
  .trend-grid {
    position: absolute;
    inset: 0 0 auto;
    height: 180px;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
  }
  .trend-grid i {
    border-top: 1px dashed var(--ui-border);
  }
  .trend-columns {
    display: flex;
    justify-content: space-around;
    gap: 6px;
    position: relative;
  }
  .trend-day {
    flex: 1;
    min-width: 0;
    text-align: center;
  }
  .trend-bars {
    height: 180px;
    display: flex;
    align-items: flex-end;
    justify-content: center;
    gap: 4px;
    padding: 0 4px;
  }
  .trend-bars span {
    height: 100%;
    width: 18px;
    max-width: 42%;
    border-radius: 3px 3px 0 0;
    transform-origin: bottom;
  }
  .trend-date {
    display: block;
    padding-top: 10px;
    color: var(--ui-text-muted);
    font-size: 12px;
    white-space: nowrap;
  }
  .trend-details {
    margin-top: 16px;
    border-top: 1px solid var(--ui-border);
  }
  summary {
    width: fit-content;
    padding: 14px 0 4px;
    min-height: 28px;
    cursor: pointer;
    color: var(--ui-focus);
  }
  summary:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: 2px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    margin-top: 8px;
    font-variant-numeric: tabular-nums;
  }
  th,
  td {
    padding: 10px 8px;
    border-bottom: 1px solid var(--ui-border);
    text-align: right;
    font-size: 12px;
  }
  th:first-child {
    text-align: left;
  }
  thead th {
    color: var(--ui-text-muted);
    font-weight: 500;
  }
  tbody th {
    font-weight: 400;
  }
  .trend-empty {
    display: grid;
    place-items: center;
    min-height: 250px;
    color: var(--ui-text-muted);
  }
  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }
  @media (max-width: 480px) {
    .trend-plot {
      gap: 8px;
    }
    .trend-columns {
      gap: 2px;
    }
    .trend-bars {
      gap: 3px;
      padding: 0 2px;
    }
  }
</style>
