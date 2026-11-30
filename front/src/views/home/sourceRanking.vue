<template>
  <a-card class="source-ranking" :body-style="{ padding: 0 }">
    <template #title>
      <div class="ranking-heading">
        <span class="ranking-icon" aria-hidden="true"
          ><DatabaseOutlined
        /></span>
        <div>
          <h2>{{ t('common.bash.sourceRanking.title') }}</h2>
          <p>{{ t('common.bash.sourceRanking.subtitle') }}</p>
        </div>
      </div>
    </template>
    <template #extra>
      <span class="ranking-period">{{
        t('common.bash.sourceRanking.period')
      }}</span>
    </template>

    <section
      :aria-label="t('common.bash.sourceRanking.title')"
      :aria-busy="loading"
    >
      <div v-if="loading" class="ranking-loading" role="status">
        <span class="ranking-sr-only">{{
          t('common.bash.sourceRanking.loading')
        }}</span>
        <div
          v-for="index in 5"
          :key="index"
          class="ranking-skeleton"
          aria-hidden="true"
        >
          <span /><span /><span />
        </div>
      </div>

      <div v-else-if="error" class="ranking-state" role="status">
        <ExclamationCircleOutlined
          class="ranking-state-icon"
          aria-hidden="true"
        />
        <h3>{{ t('common.bash.sourceRanking.error') }}</h3>
        <p>{{ t('common.bash.sourceRanking.errorHint') }}</p>
        <a-button class="ranking-retry" @click="emit('retry')">
          <template #icon><ReloadOutlined aria-hidden="true" /></template>
          {{ t('common.bash.sourceRanking.retry') }}
        </a-button>
      </div>

      <div v-else-if="!rankings.length" class="ranking-state" role="status">
        <DatabaseOutlined class="ranking-state-icon" aria-hidden="true" />
        <h3>{{ t('common.bash.sourceRanking.empty') }}</h3>
        <p>{{ t('common.bash.sourceRanking.emptyHint') }}</p>
      </div>

      <template v-else>
        <div class="ranking-summary">
          <div>
            <span>{{ t('common.bash.sourceRanking.listed') }}</span>
            <strong>{{ rankings.length }}<small> / 10</small></strong>
          </div>
          <div>
            <span>{{ t('common.bash.sourceRanking.total') }}</span>
            <strong>{{ formatCount(total) }}</strong>
          </div>
        </div>

        <table class="ranking-table">
          <caption class="ranking-sr-only">{{
            t('common.bash.sourceRanking.subtitle')
          }}</caption>
          <thead>
            <tr>
              <th scope="col" class="ranking-position">{{
                t('common.bash.sourceRanking.rank')
              }}</th>
              <th scope="col">{{ t('common.table.source') }}</th>
              <th scope="col" class="ranking-count">{{
                t('common.bash.sourceRanking.orders')
              }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(item, index) in rankings"
              :key="item.source"
              :class="{ 'is-leading': index < 3 }"
            >
              <td class="ranking-position">
                <span class="ranking-number">{{
                  String(index + 1).padStart(2, '0')
                }}</span>
              </td>
              <th scope="row" class="ranking-source">
                <span class="ranking-name">{{
                  item.source || t('common.bash.sourceRanking.unnamed')
                }}</span>
                <div class="ranking-track" aria-hidden="true">
                  <span
                    :style="{
                      transform: `scaleX(${maximum ? item.count / maximum : 0})`,
                    }"
                  />
                </div>
              </th>
              <td class="ranking-count">{{ formatCount(item.count) }}</td>
            </tr>
          </tbody>
        </table>
        <p class="ranking-footnote">{{
          t('common.bash.sourceRanking.note')
        }}</p>
      </template>
    </section>
  </a-card>
</template>

<script setup lang="ts">
  import { computed } from 'vue';
  import { useI18n } from 'vue-i18n';
  import {
    DatabaseOutlined,
    ExclamationCircleOutlined,
    ReloadOutlined,
  } from '@ant-design/icons-vue';
  import type { SourceRankEntry } from '@/apis/dash';

  const props = withDefaults(
    defineProps<{
      sources: SourceRankEntry[];
      loading?: boolean;
      error?: boolean;
    }>(),
    { loading: false, error: false },
  );
  const emit = defineEmits<{ retry: [] }>();
  const { t, locale } = useI18n();

  const rankings = computed(() =>
    props.sources
      .filter((item) => Number.isFinite(item.count) && item.count >= 0)
      .sort((a, b) => b.count - a.count)
      .slice(0, 10),
  );
  const maximum = computed(() => rankings.value[0]?.count ?? 0);
  const total = computed(() =>
    rankings.value.reduce((sum, item) => sum + item.count, 0),
  );
  const numberFormat = computed(
    () => new Intl.NumberFormat(locale.value.replace('_', '-')),
  );
  const formatCount = (value: number) => numberFormat.value.format(value);
</script>

<style lang="less" scoped>
  .source-ranking {
    color: var(--ui-text);

    :deep(.ant-card-head) {
      min-height: 80px;
      padding: 0 20px;
      background: var(--ui-surface);
    }

    :deep(.ant-card-head-title) {
      padding: 16px 0;
      white-space: normal;
    }

    :deep(.ant-card-extra) {
      margin-left: 12px;
    }
  }

  .ranking-heading {
    display: flex;
    align-items: center;
    gap: 12px;

    h2 {
      margin: 0;
      color: var(--ui-text);
      font-size: 15px;
      font-weight: 600;
      line-height: 1.5;
    }

    p {
      margin: 3px 0 0;
      color: var(--ui-text-muted);
      font-size: 12px;
      font-weight: 400;
      line-height: 1.5;
    }
  }

  .ranking-icon {
    display: grid;
    flex-shrink: 0;
    width: 36px;
    height: 36px;
    place-items: center;
    border: 1px solid var(--ui-border);
    border-radius: 8px;
    background: var(--ui-surface-2);
    color: var(--ui-focus);
    font-size: 18px;
  }

  .ranking-period {
    display: inline-block;
    padding: 3px 8px;
    border: 1px solid var(--ui-border);
    border-radius: 4px;
    color: var(--ui-text-muted);
    font-size: 12px;
    white-space: nowrap;
  }

  .ranking-summary {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 16px;
    padding: 16px 20px;
    border-bottom: 1px solid var(--ui-border);
    background: var(--ui-surface-2);

    > div {
      display: flex;
      min-width: 0;
      flex-direction: column;
      gap: 3px;

      + div {
        padding-left: 20px;
        border-left: 1px solid var(--ui-border);
      }
    }

    span,
    small {
      color: var(--ui-text-muted);
      font-size: 12px;
      font-weight: 400;
    }

    strong {
      font-size: 22px;
      font-weight: 600;
      line-height: 1.4;
      font-variant-numeric: tabular-nums;
      overflow-wrap: anywhere;
    }
  }

  .ranking-table {
    width: 100%;
    table-layout: fixed;
    border-collapse: collapse;

    th,
    td {
      box-sizing: border-box;
    }

    thead th {
      padding: 13px 0 6px;
      color: var(--ui-text-muted);
      font-size: 12px;
      font-weight: 400;
      text-align: left;
    }

    tbody tr {
      transition: background-color 150ms ease;

      &:hover {
        background: var(--ui-row-hover);
      }
    }

    tbody td,
    tbody th {
      padding-top: 9px;
      padding-bottom: 9px;
      vertical-align: middle;
    }

    .ranking-position {
      width: 64px;
      padding-left: 20px;
    }

    .ranking-count {
      width: 100px;
      padding-right: 20px;
      padding-left: 12px;
      text-align: right;
      font-variant-numeric: tabular-nums;
      overflow-wrap: anywhere;
    }

    tbody .ranking-count {
      font-weight: 600;
    }
  }

  .ranking-number {
    display: grid;
    width: 26px;
    height: 26px;
    place-items: center;
    border-radius: 5px;
    color: var(--ui-text-muted);
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }

  .is-leading .ranking-number {
    background: var(--ui-row-hover);
    color: var(--ui-focus);
    font-weight: 600;
  }

  .ranking-source {
    font-weight: 400;
    text-align: left;
  }

  .ranking-name {
    display: block;
    margin-bottom: 7px;
    line-height: 1.5;
    overflow-wrap: anywhere;
  }

  .ranking-track {
    height: 4px;
    overflow: hidden;
    border-radius: 2px;
    background: var(--ui-border);

    span {
      display: block;
      width: 100%;
      height: 100%;
      border-radius: inherit;
      background: var(--ui-focus);
      opacity: 0.5;
      transform-origin: left;
    }
  }

  .is-leading .ranking-track span {
    opacity: 1;
  }

  .ranking-footnote {
    margin: 6px 0 0;
    padding: 12px 20px;
    border-top: 1px solid var(--ui-border);
    color: var(--ui-text-muted);
    font-size: 12px;
    line-height: 1.6;
  }

  .ranking-state {
    display: flex;
    min-height: 312px;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    padding: 32px 24px;
    text-align: center;

    h3 {
      margin: 16px 0 6px;
      color: var(--ui-text);
      font-size: 14px;
      font-weight: 600;
    }

    p {
      margin: 0;
      color: var(--ui-text-muted);
      font-size: 13px;
      line-height: 1.7;
    }
  }

  .ranking-state-icon {
    color: var(--ui-text-muted);
    font-size: 30px;
  }

  .ranking-retry {
    min-width: 88px;
    min-height: 44px;
    margin-top: 20px;
  }

  .ranking-loading {
    min-height: 312px;
    padding: 20px;
  }

  .ranking-skeleton {
    display: grid;
    grid-template-columns: 26px 1fr 40px;
    align-items: center;
    gap: 16px;
    height: 52px;

    span {
      height: 12px;
      border-radius: 4px;
      background: var(--ui-border);

      &:first-child {
        height: 26px;
      }
    }
  }

  .ranking-sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  @media (max-width: 480px) {
    .source-ranking :deep(.ant-card-head) {
      padding: 0 16px;
    }

    .ranking-summary {
      padding: 16px;
    }

    .ranking-table {
      .ranking-position {
        width: 52px;
        padding-left: 16px;
      }

      .ranking-count {
        width: 90px;
        padding-right: 16px;
      }
    }

    .ranking-footnote {
      padding: 12px 16px;
    }
  }
</style>
