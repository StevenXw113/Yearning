<template>
  <main class="home-dashboard">
    <header class="dashboard-header">
      <div>
        <p class="dashboard-eyebrow">{{ t('common.home.workspace') }}</p>
        <h1>{{ t('common.home.title') }}</h1>
        <p class="dashboard-description">{{ t('common.home.description') }}</p>
      </div>
      <a-button
        class="dashboard-refresh"
        :loading="refreshing"
        @click="refreshAll"
      >
        <template #icon><ReloadOutlined aria-hidden="true" /></template>
        {{ t('common.home.refresh') }}
      </a-button>
    </header>

    <div v-if="bannerError" class="dashboard-error" role="status">
      <ExclamationCircleOutlined aria-hidden="true" />
      <span>{{ t('common.home.metricsError') }}</span>
      <a-button type="link" @click="getBanner">{{
        t('common.bash.sourceRanking.retry')
      }}</a-button>
    </div>

    <section
      class="overview-grid"
      :aria-label="t('common.home.overview')"
      :aria-busy="bannerLoading"
    >
      <article v-for="metric in overview" :key="metric.key" class="metric-card">
        <div class="metric-heading"
          ><span>{{ metric.label }}</span
          ><span class="metric-icon" aria-hidden="true"
            ><component :is="metric.icon" /></span
        ></div>
        <a-skeleton-input v-if="bannerLoading" active class="metric-skeleton" />
        <strong v-else class="metric-value">{{
          formatCount(metric.value)
        }}</strong>
        <p>{{ metric.caption }}</p>
      </article>
    </section>

    <section
      class="personal-panel"
      :aria-labelledby="'personal-heading'"
      :aria-busy="bannerLoading"
    >
      <div class="personal-intro"
        ><h2 id="personal-heading">{{ t('common.home.myWork') }}</h2
        ><span class="period-label">{{ windowLabel }}</span></div
      >
      <dl class="personal-metrics">
        <div
          v-for="metric in personal"
          :key="metric.key"
          :class="{ 'pending-metric': metric.key === 'self_audit' }"
        >
          <dt>{{ metric.label }}</dt
          ><dd>{{ bannerLoading ? '—' : formatCount(metric.value) }}</dd>
        </div>
      </dl>
    </section>

    <div class="dashboard-grid">
      <div class="dashboard-main">
        <section
          class="dashboard-panel trend-panel"
          aria-labelledby="trend-heading"
          :aria-busy="bannerLoading"
        >
          <div class="panel-heading"
            ><div
              ><h2 id="trend-heading">{{ t('common.home.trend') }}</h2
              ><p>{{ t('common.home.trendHint') }}</p></div
            ><LineChartOutlined class="panel-icon" aria-hidden="true"
          /></div>
          <a-skeleton v-if="bannerLoading" active :paragraph="{ rows: 5 }" />
          <div v-else-if="bannerError" class="panel-state">{{
            t('common.home.metricsError')
          }}</div>
          <ActivityTrend v-else :activity="banner?.total_order ?? []" />
        </section>

        <section
          class="dashboard-panel board-panel"
          aria-labelledby="board-heading"
          :aria-busy="boardLoading"
        >
          <div class="panel-heading"
            ><div class="board-heading"
              ><NotificationOutlined aria-hidden="true" /><h2
                id="board-heading"
                >{{ t('common.board') }}</h2
              ></div
            ></div
          >
          <a-skeleton v-if="boardLoading" active :paragraph="{ rows: 2 }" />
          <div v-else-if="boardError" class="panel-state" role="status"
            ><p>{{ t('common.home.boardError') }}</p
            ><a-button @click="getBoard">{{
              t('common.bash.sourceRanking.retry')
            }}</a-button></div
          >
          <div
            v-else-if="boardHasContent"
            class="board-content"
            v-html="boardContent"
          />
          <p v-else class="board-empty">{{ t('common.home.noBoard') }}</p>
        </section>
      </div>
      <SourceRanking
        :sources="rankedSources"
        :loading="rankingLoading"
        :error="rankingError"
        @retry="getRanking"
      />
    </div>
  </main>
</template>

<script setup lang="ts">
  import { computed, onMounted, ref } from 'vue';
  import { useI18n } from 'vue-i18n';
  import {
    DatabaseOutlined,
    FileTextOutlined,
    SearchOutlined,
    TeamOutlined,
    ReloadOutlined,
    LineChartOutlined,
    NotificationOutlined,
    ExclamationCircleOutlined,
  } from '@ant-design/icons-vue';
  import SourceRanking from './sourceRanking.vue';
  import ActivityTrend from './activityTrend.vue';
  import { getBannerContext, getTopContext } from '@/apis/dash';
  import type { DashboardBanner, SourceRankEntry } from '@/apis/dash';
  import { getBoardContext } from '@/apis/board';
  import { sanitizeHTML } from '@/lib/sanitize';

  const { t, locale } = useI18n();
  const banner = ref<DashboardBanner | null>(null);
  const bannerLoading = ref(true);
  const bannerError = ref(false);
  const rankedSources = ref<SourceRankEntry[]>([]);
  const rankingLoading = ref(true);
  const rankingError = ref(false);
  const boardContent = ref('');
  const boardLoading = ref(true);
  const boardError = ref(false);
  const refreshing = ref(false);
  const formatCount = (value: number | undefined) =>
    value === undefined || !Number.isFinite(value)
      ? '—'
      : new Intl.NumberFormat(locale.value.replace('_', '-')).format(value);
  const overview = computed(() => [
    {
      key: 'order',
      label: t('common.home.changeOrders'),
      value: banner.value?.order,
      caption: t('common.home.allTime'),
      icon: FileTextOutlined,
    },
    {
      key: 'query',
      label: t('common.home.queryOrders'),
      value: banner.value?.query,
      caption: t('common.home.allTime'),
      icon: SearchOutlined,
    },
    {
      key: 'source',
      label: t('common.table.source'),
      value: banner.value?.source,
      caption: t('common.home.configuredSources'),
      icon: DatabaseOutlined,
    },
    {
      key: 'user',
      label: t('menu.manage.user'),
      value: banner.value?.user,
      caption: t('common.home.platformAccounts'),
      icon: TeamOutlined,
    },
  ]);
  const personal = computed(() => [
    {
      key: 'self_dml',
      label: t('common.bash.self.dml'),
      value: banner.value?.self_dml,
    },
    {
      key: 'self_ddl',
      label: t('common.bash.self.ddl'),
      value: banner.value?.self_ddl,
    },
    {
      key: 'self_query',
      label: t('common.bash.self.query'),
      value: banner.value?.self_query,
    },
    {
      key: 'self_audit',
      label: t('common.bash.self.audit'),
      value: banner.value?.self_audit,
    },
  ]);
  const windowLabel = computed(() =>
    banner.value?.window_days
      ? t('common.home.recentDays', { days: banner.value.window_days })
      : t('common.home.personalWindow'),
  );
  const boardHasContent = computed(
    () =>
      Boolean(
        boardContent.value
          .replace(/<[^>]*>/g, '')
          .replace(/&nbsp;/g, '')
          .trim(),
      ) || /<(img|video|hr)\b/i.test(boardContent.value),
  );

  const getBanner = async () => {
    bannerLoading.value = true;
    bannerError.value = false;
    try {
      const { data } = await getBannerContext();
      if (!data.payload) throw new Error('Missing dashboard data');
      banner.value = data.payload;
    } catch {
      banner.value = null;
      bannerError.value = true;
    } finally {
      bannerLoading.value = false;
    }
  };
  const getRanking = async () => {
    rankingLoading.value = true;
    rankingError.value = false;
    try {
      const { data } = await getTopContext();
      rankedSources.value = Array.isArray(data.payload) ? data.payload : [];
    } catch {
      rankingError.value = true;
    } finally {
      rankingLoading.value = false;
    }
  };
  const getBoard = async () => {
    boardLoading.value = true;
    boardError.value = false;
    try {
      const { data } = await getBoardContext();
      boardContent.value = sanitizeHTML(
        typeof data.payload === 'string' ? data.payload : '',
      );
    } catch {
      boardError.value = true;
    } finally {
      boardLoading.value = false;
    }
  };
  const refreshAll = async () => {
    if (refreshing.value) return;
    refreshing.value = true;
    try {
      await Promise.all([getBanner(), getRanking(), getBoard()]);
    } finally {
      refreshing.value = false;
    }
  };
  onMounted(refreshAll);
</script>

<style scoped>
  .home-dashboard {
    max-width: 1600px;
    margin: 0 auto;
    padding: 8px 0 24px;
    color: var(--ui-text);
  }
  .dashboard-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 24px;
    margin-bottom: 24px;
  }
  .dashboard-eyebrow {
    margin: 0 0 4px;
    color: var(--ui-focus);
    font-size: 12px;
    font-weight: 600;
  }
  h1 {
    margin: 0;
    font-size: 28px;
    line-height: 1.4;
    letter-spacing: -0.5px;
    font-weight: 650;
  }
  .dashboard-description {
    margin: 6px 0 0;
    color: var(--ui-text-muted);
    font-size: 14px;
  }
  .dashboard-refresh {
    min-height: 44px;
    flex-shrink: 0;
  }
  .overview-grid {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 16px;
    margin-bottom: 20px;
  }
  .metric-card {
    min-width: 0;
    padding: 20px;
    border: 1px solid var(--ui-border);
    border-radius: 10px;
    background: var(--ui-surface);
  }
  .metric-heading {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
    color: var(--ui-text-muted);
    font-size: 14px;
  }
  .metric-icon {
    display: grid;
    place-items: center;
    width: 34px;
    height: 34px;
    border-radius: 8px;
    background: var(--ui-surface-2);
    color: var(--ui-focus);
    font-size: 17px;
  }
  .metric-value {
    display: block;
    margin-top: 12px;
    font-size: clamp(26px, 2.6vw, 36px);
    line-height: 1.35;
    font-weight: 650;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .metric-card p {
    margin: 8px 0 0;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  .metric-skeleton {
    display: block;
    margin-top: 16px;
    max-width: 100%;
  }
  .personal-panel {
    display: flex;
    align-items: center;
    gap: 24px;
    margin-bottom: 20px;
    padding: 20px;
    border: 1px solid var(--ui-border);
    border-radius: 10px;
    background: var(--ui-surface);
  }
  h2 {
    margin: 0;
    color: var(--ui-text);
    font-size: 16px;
    font-weight: 600;
    line-height: 1.5;
  }
  .personal-intro {
    flex: 0 0 auto;
    padding-right: 24px;
    border-right: 1px solid var(--ui-border);
  }
  .period-label {
    display: inline-block;
    margin-top: 6px;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  .personal-metrics {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 20px;
    flex: 1;
    margin: 0;
    min-width: 0;
  }
  .personal-metrics dt {
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  .personal-metrics dd {
    margin: 6px 0 0;
    font-size: 24px;
    line-height: 1.4;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .pending-metric dd {
    color: var(--ui-focus);
  }
  .dashboard-grid {
    display: grid;
    grid-template-columns: minmax(0, 1.65fr) minmax(320px, 1fr);
    gap: 20px;
    align-items: start;
  }
  .dashboard-main {
    display: grid;
    gap: 20px;
    min-width: 0;
  }
  .dashboard-panel {
    padding: 20px;
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 10px;
    min-width: 0;
  }
  .panel-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    margin-bottom: 24px;
  }
  .panel-heading p {
    margin: 4px 0 0;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  .panel-icon {
    color: var(--ui-text-muted);
    font-size: 20px;
  }
  .board-heading {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .board-heading > .anticon {
    color: var(--ui-focus);
    font-size: 17px;
  }
  .board-panel .panel-heading {
    margin-bottom: 16px;
  }
  .board-content {
    font-size: 14px;
    line-height: 1.8;
    overflow-wrap: anywhere;
  }
  .board-content :deep(img),
  .board-content :deep(video) {
    max-width: 100%;
    height: auto;
  }
  .board-content :deep(pre),
  .board-content :deep(table) {
    max-width: 100%;
    overflow-x: auto;
    display: block;
  }
  .board-content :deep(p:first-child) {
    margin-top: 0;
  }
  .board-content :deep(p:last-child) {
    margin-bottom: 0;
  }
  .board-empty,
  .panel-state {
    color: var(--ui-text-muted);
    padding: 20px 0;
    margin: 0;
  }
  .dashboard-error {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
    padding: 8px 16px;
    border: 1px solid var(--ui-border);
    background: var(--ui-surface);
    border-radius: 8px;
    margin-bottom: 16px;
  }
  .dashboard-error .ant-btn,
  .panel-state .ant-btn {
    min-height: 44px;
  }
  .dashboard-grid > :deep(.source-ranking) {
    border-radius: 10px;
    overflow: hidden;
    min-width: 0;
  }
  @media (max-width: 1100px) {
    .dashboard-grid {
      grid-template-columns: minmax(0, 1.3fr) minmax(300px, 1fr);
    }
    .personal-panel {
      display: block;
    }
    .personal-intro {
      display: flex;
      align-items: center;
      gap: 12px;
      border: 0;
      padding: 0;
      margin-bottom: 20px;
    }
    .period-label {
      margin: 0;
    }
  }
  @media (max-width: 850px) {
    .dashboard-grid {
      grid-template-columns: minmax(0, 1fr);
    }
    .overview-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @media (max-width: 480px) {
    .dashboard-header {
      align-items: flex-start;
      gap: 12px;
    }
    h1 {
      font-size: 24px;
    }
    .dashboard-description {
      font-size: 13px;
    }
    .dashboard-refresh {
      padding-inline: 10px;
    }
    .overview-grid {
      gap: 12px;
    }
    .metric-card,
    .dashboard-panel,
    .personal-panel {
      padding: 16px;
    }
    .metric-heading {
      font-size: 13px;
    }
    .metric-icon {
      width: 28px;
      height: 28px;
      font-size: 15px;
    }
    .personal-metrics {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 20px 16px;
    }
  }
</style>
