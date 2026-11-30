<template>
  <section
    class="activity-trend"
    :class="{ 'trend-expanded': expanded }"
    :aria-label="t('common.home.trend')"
  >
    <div v-if="!days.length" class="trend-empty" role="status">
      {{ t('common.home.noTrend') }}
    </div>
    <template v-else>
      <div class="trend-legend">
        <button
          type="button"
          class="series-toggle"
          :aria-pressed="showChange"
          :disabled="showChange && !showQuery"
          @click="showChange = !showChange"
          ><i class="order-key" />{{ t('common.home.changeOrders') }}</button
        >
        <button
          type="button"
          class="series-toggle"
          :aria-pressed="showQuery"
          :disabled="showQuery && !showChange"
          @click="showQuery = !showQuery"
          ><i class="query-key" />{{ t('common.home.queryOrders') }}</button
        >
      </div>
      <div class="trend-plot">
        <div class="trend-axis" aria-hidden="true">
          <span v-for="tick in ticks" :key="tick">{{ format(tick) }}</span>
        </div>
        <div class="trend-chart">
          <div class="trend-grid" aria-hidden="true"
            ><i v-for="line in 5" :key="line"
          /></div>
          <div class="trend-columns">
            <div v-for="day in days" :key="day.date" class="trend-day">
              <button
                type="button"
                class="trend-day-button"
                :class="{ 'is-selected': selectedDate === day.date }"
                :aria-label="dayLabel(day)"
                :aria-pressed="selectedDate === day.date"
                @click="selectDay(day.date)"
              >
                <span class="trend-bars" aria-hidden="true">
                  <span
                    v-if="showChange"
                    :key="`order-${selectedDate === day.date ? selection : 0}`"
                    class="order-bar"
                    :style="{
                      '--bar-scale': day.total_order / maximum,
                      'transform': `scaleY(${day.total_order / maximum})`,
                    }"
                  />
                  <span
                    v-if="showQuery"
                    :key="`query-${selectedDate === day.date ? selection : 0}`"
                    class="query-bar"
                    :style="{
                      '--bar-scale': day.total_query / maximum,
                      'transform': `scaleY(${day.total_query / maximum})`,
                    }"
                  />
                  <span
                    v-if="selectedDate === day.date"
                    :key="selection"
                    class="trend-pulse"
                  />
                </span>
                <span class="trend-date" aria-hidden="true">{{
                  day.date.slice(5)
                }}</span>
              </button>
            </div>
          </div>
        </div>
      </div>
      <div
        class="trend-selection"
        role="status"
        aria-live="polite"
        aria-atomic="true"
      >
        <template v-if="selectedDay">
          <time :datetime="selectedDay.date">{{ selectedDay.date }}</time>
          <dl>
            <div v-if="showChange" class="selection-order"
              ><dt>{{ t('common.home.changeOrders') }}</dt
              ><dd>{{ format(selectedDay.total_order) }}</dd></div
            >
            <div v-if="showQuery" class="selection-query"
              ><dt>{{ t('common.home.queryOrders') }}</dt
              ><dd>{{ format(selectedDay.total_query) }}</dd></div
            >
          </dl>
        </template>
        <p v-else class="trend-interaction-hint">{{
          t('common.home.selectTrendDay')
        }}</p>
      </div>
      <details class="trend-details">
        <summary>{{ t('common.home.dailyDetails') }}</summary>
        <table>
          <caption class="sr-only">{{ t('common.home.trend') }}</caption>
          <thead
            ><tr
              ><th scope="col">{{ t('common.home.date') }}</th
              ><th v-if="showChange" scope="col">{{
                t('common.home.changeOrders')
              }}</th
              ><th v-if="showQuery" scope="col">{{
                t('common.home.queryOrders')
              }}</th></tr
            ></thead
          >
          <tbody
            ><tr v-for="day in days" :key="day.date"
              ><th scope="row">{{ day.date }}</th
              ><td v-if="showChange">{{ format(day.total_order) }}</td
              ><td v-if="showQuery">{{ format(day.total_query) }}</td></tr
            ></tbody
          >
        </table>
      </details>
    </template>
  </section>
</template>

<script setup lang="ts">
  import { computed, ref } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { DailyActivity } from '@/apis/dash';

  const props = defineProps<{
    activity: DailyActivity[];
    expanded?: boolean;
  }>();
  const selectedDate = defineModel<string>('selectedDate', { default: '' });
  const showChange = defineModel<boolean>('showChange', { default: true });
  const showQuery = defineModel<boolean>('showQuery', { default: true });
  const selection = ref(0);
  const selectDay = (date: string) => {
    selectedDate.value = date;
    selection.value++;
  };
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
  const selectedDay = computed(() =>
    days.value.find((day) => day.date === selectedDate.value),
  );
  const maximum = computed(() =>
    Math.max(
      4,
      Math.ceil(
        Math.max(
          0,
          ...days.value.flatMap((day) => [
            showChange.value ? day.total_order : 0,
            showQuery.value ? day.total_query : 0,
          ]),
        ) / 4,
      ) * 4,
    ),
  );
  const ticks = computed(() =>
    Array.from({ length: 5 }, (_, i) => (maximum.value * (4 - i)) / 4),
  );
  const dayLabel = (day: DailyActivity) =>
    [
      day.date,
      showChange.value
        ? t('common.home.changeOrders') + ' ' + format(day.total_order)
        : '',
      showQuery.value
        ? t('common.home.queryOrders') + ' ' + format(day.total_query)
        : '',
    ]
      .filter(Boolean)
      .join(' · ');
  const format = (value: number) =>
    new Intl.NumberFormat(locale.value.replace('_', '-')).format(value);
</script>

<style scoped>
  .activity-trend {
    --trend-height: 180px;
    min-width: 0;
  }
  .trend-expanded {
    --trend-height: clamp(240px, 42vh, 380px);
  }
  .trend-legend {
    display: flex;
    flex-wrap: wrap;
    gap: 20px;
    margin-bottom: 24px;
    color: var(--ui-text-muted);
  }
  .series-toggle {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 4px 8px;
    min-height: 44px;
    border: 1px solid var(--ui-border);
    border-radius: 6px;
    background: transparent;
    color: inherit;
    font: inherit;
    cursor: pointer;
  }
  .series-toggle[aria-pressed='false'] {
    opacity: 0.55;
    text-decoration: line-through;
  }
  .series-toggle:hover:not(:disabled) {
    background: var(--ui-surface-2);
  }
  .series-toggle:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: 2px;
  }
  .series-toggle:disabled {
    cursor: default;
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
    height: calc(var(--trend-height) + 36px);
  }
  .trend-axis {
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    height: var(--trend-height);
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
    height: var(--trend-height);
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
    position: relative;
    height: var(--trend-height);
    display: flex;
    align-items: flex-end;
    justify-content: center;
    gap: 4px;
    padding: 0 4px;
  }
  .trend-bars > .order-bar,
  .trend-bars > .query-bar {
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
  .trend-day-button {
    position: relative;
    display: block;
    width: 100%;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: inherit;
    font: inherit;
    cursor: pointer;
    transition: background 160ms ease;
  }
  .trend-day-button:hover,
  .trend-day-button.is-selected {
    background: var(--ui-surface-2);
  }
  .trend-day-button:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: 2px;
  }
  .trend-day-button.is-selected .trend-date {
    color: var(--ui-focus);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 5px;
  }
  .is-selected .order-bar,
  .is-selected .query-bar {
    animation: trend-bar-press 280ms ease-out;
  }
  .trend-pulse {
    position: absolute;
    inset: 0;
    border-radius: 6px;
    background: var(--ui-focus);
    pointer-events: none;
    opacity: 0;
    animation: trend-click-pulse 320ms ease-out;
  }
  @keyframes trend-bar-press {
    0% {
      transform: scaleY(calc(var(--bar-scale) * 0.88));
    }
    65% {
      transform: scaleY(calc(var(--bar-scale) * 1.02));
    }
    100% {
      transform: scaleY(var(--bar-scale));
    }
  }
  @keyframes trend-click-pulse {
    from {
      opacity: 0.18;
    }
    to {
      opacity: 0;
    }
  }
  .trend-selection {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 12px;
    min-height: 70px;
    margin-top: 16px;
    padding: 12px 14px;
    border: 1px solid var(--ui-border);
    border-radius: 8px;
    background: var(--ui-surface-2);
    font-variant-numeric: tabular-nums;
  }
  .trend-selection time {
    font-size: 13px;
    font-weight: 600;
  }
  .trend-selection dl {
    display: flex;
    flex-wrap: wrap;
    gap: 20px;
    margin: 0;
  }
  .trend-selection dl > div {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }
  .trend-selection dt,
  .trend-interaction-hint {
    margin: 0;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  .trend-selection dd {
    margin: 0;
    font-size: 20px;
    font-weight: 600;
  }
  .selection-order dd {
    color: var(--ui-focus);
  }
  .selection-query dd {
    color: var(--ui-chart-secondary);
  }
  @media (prefers-reduced-motion: reduce) {
    .trend-day-button {
      transition: none;
    }
    .is-selected .order-bar,
    .is-selected .query-bar,
    .trend-pulse {
      animation: none;
    }
  }
</style>
