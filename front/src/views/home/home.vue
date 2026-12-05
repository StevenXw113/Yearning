<template>
  <main class="home-dashboard">
    <header class="workspace-welcome"
      ><div
        ><span class="workspace-eyebrow">{{ t('common.workspace.title') }}</span
        ><h1>{{
          t('common.home.welcome', {
            name: userStore.account.real_name || userStore.account.user,
          })
        }}</h1
        ><p>{{ t('common.home.welcomeHint') }}</p></div
      ><div class="welcome-actions"
        ><a-button @click="$router.push('/server/order/common/list')">{{
          t('menu.order.self')
        }}</a-button
        ><a-button type="primary" @click="$router.push('/apply/list')"
          ><template #icon><PlusOutlined /></template
          >{{ t('common.home.newOrder') }}</a-button
        ></div
      ></header
    >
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
          ><RouterLink
            class="metric-icon"
            :to="metric.to"
            :aria-label="metric.label"
            ><component :is="metric.icon" aria-hidden="true" /></RouterLink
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
          ><dd
            ><RouterLink :to="metric.to" :aria-label="metric.label">{{
              bannerLoading ? '—' : formatCount(metric.value)
            }}</RouterLink></dd
          >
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
            ><button
              class="trend-expand"
              type="button"
              :aria-label="t('common.home.expandTrend')"
              :title="t('common.home.expandTrend')"
              aria-haspopup="dialog"
              :aria-expanded="trendExpanded"
              :disabled="bannerLoading || bannerError"
              @click="trendExpanded = true"
              ><LineChartOutlined class="panel-icon" aria-hidden="true"
            /></button>
          </div>
          <a-skeleton v-if="bannerLoading" active :paragraph="{ rows: 5 }" />
          <div v-else-if="bannerError" class="panel-state">{{
            t('common.home.metricsError')
          }}</div>
          <ActivityTrend
            v-else
            v-model:selected-date="trendSelectedDate"
            v-model:show-change="showChange"
            v-model:show-query="showQuery"
            :activity="banner?.total_order ?? []"
          />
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
    <a-modal
      v-model:open="trendExpanded"
      :title="t('common.home.trend')"
      :footer="null"
      :width="960"
      :style="{ top: '8vh', maxWidth: 'calc(100vw - 32px)' }"
    >
      <p class="trend-modal-hint">{{ t('common.home.trendHint') }}</p>
      <ActivityTrend
        v-model:selected-date="trendSelectedDate"
        v-model:show-change="showChange"
        v-model:show-query="showQuery"
        :activity="banner?.total_order ?? []"
        expanded
      />
    </a-modal>
  </main>
</template>

<script setup lang="ts">
  import { computed, onMounted, ref } from 'vue';
  import { RouterLink } from 'vue-router';
  import { useI18n } from 'vue-i18n';
  import {
    DatabaseOutlined,
    FileTextOutlined,
    SearchOutlined,
    TeamOutlined,
    LineChartOutlined,
    NotificationOutlined,
    ExclamationCircleOutlined,
  } from '@ant-design/icons-vue';
  import { PlusOutlined } from '@ant-design/icons-vue';
  import { useUserStore } from '@/store';
  import SourceRanking from './sourceRanking.vue';
  import ActivityTrend from './activityTrend.vue';
  import { getBannerContext, getTopContext } from '@/apis/dash';
  import type { DashboardBanner, SourceRankEntry } from '@/apis/dash';
  import { getBoardContext } from '@/apis/board';
  import { sanitizeHTML } from '@/lib/sanitize';

  const { t, locale } = useI18n();
  const userStore = useUserStore();
  const banner = ref<DashboardBanner | null>(null);
  const bannerLoading = ref(true);
  const bannerError = ref(false);
  const rankedSources = ref<SourceRankEntry[]>([]);
  const rankingLoading = ref(true);
  const rankingError = ref(false);
  const boardContent = ref('');
  const boardLoading = ref(true);
  const boardError = ref(false);
  const trendExpanded = ref(false);
  const trendSelectedDate = ref('');
  const showChange = ref(true);
  const showQuery = ref(true);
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
      to: '/server/order/audit/list',
    },
    {
      key: 'query',
      label: t('common.home.queryOrders'),
      value: banner.value?.query,
      caption: t('common.home.allTime'),
      icon: SearchOutlined,
      to: '/server/query/list',
    },
    {
      key: 'source',
      label: t('common.table.source'),
      value: banner.value?.source,
      caption: t('common.home.configuredSources'),
      icon: DatabaseOutlined,
      to: '/manager/db',
    },
    {
      key: 'user',
      label: t('menu.manage.user'),
      value: banner.value?.user,
      caption: t('common.home.platformAccounts'),
      icon: TeamOutlined,
      to: '/manager/user',
    },
  ]);
  const personal = computed(() => [
    {
      key: 'self_dml',
      label: t('common.bash.self.dml'),
      value: banner.value?.self_dml,
      to: {
        path: '/server/order/common/list',
        query: { type: '1', days: '30' },
      },
    },
    {
      key: 'self_ddl',
      label: t('common.bash.self.ddl'),
      value: banner.value?.self_ddl,
      to: {
        path: '/server/order/common/list',
        query: { type: '0', days: '30' },
      },
    },
    {
      key: 'self_query',
      label: t('common.bash.self.query'),
      value: banner.value?.self_query,
      to: { path: '/server/query/list', query: { scope: 'mine', days: '30' } },
    },
    {
      key: 'self_audit',
      label: t('common.bash.self.audit'),
      value: banner.value?.self_audit,
      to: {
        path: '/server/order/audit/list',
        query: { status: '2', days: '30' },
      },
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
  onMounted(() => Promise.all([getBanner(), getRanking(), getBoard()]));
</script>

<style scoped>
  .workspace-welcome {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 20px;
    margin-bottom: 28px;
  }
  .workspace-eyebrow {
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  .workspace-welcome h1 {
    font-size: 27px;
    font-weight: 650;
    letter-spacing: -0.6px;
    line-height: 1.4;
    margin: 6px 0 8px;
    color: var(--ui-text);
  }
  .workspace-welcome p {
    color: var(--ui-text-muted);
    font-size: 13px;
    margin: 0;
  }
  .welcome-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
  }
  @media (max-width: 767px) {
    .workspace-welcome {
      margin-bottom: 24px;
    }
    .workspace-welcome h1 {
      font-size: 24px;
    }
  }

  .home-dashboard {
    max-width: 1600px;
    margin: 0 auto;
    padding: 0 0 24px;
    color: var(--ui-text);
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
    background: var(--ui-accent-soft);
    color: var(--ui-focus);
    font-size: 17px;
    text-decoration: none;
    min-width: 44px;
    min-height: 44px;
  }
  .metric-icon:hover,
  .personal-metrics a:hover {
    color: var(--ui-focus);
    background: var(--ui-surface-2);
  }
  .metric-icon:focus-visible,
  .personal-metrics a:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: 3px;
  }
  .personal-metrics a {
    display: inline-flex;
    align-items: center;
    min-width: 44px;
    min-height: 44px;
    border-radius: 4px;
    color: inherit;
    text-decoration: underline;
    text-decoration-thickness: 1px;
    text-underline-offset: 5px;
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
  .trend-expand {
    display: grid;
    place-items: center;
    flex: 0 0 44px;
    width: 44px;
    height: 44px;
    border: 1px solid transparent;
    border-radius: 8px;
    background: transparent;
    cursor: pointer;
    transition:
      background 160ms ease,
      border-color 160ms ease;
  }
  .trend-expand:hover:not(:disabled),
  .trend-expand[aria-expanded='true'] {
    background: var(--ui-surface-2);
    border-color: var(--ui-border);
  }
  .trend-expand:hover .panel-icon {
    color: var(--ui-focus);
  }
  .trend-expand:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: 2px;
  }
  .trend-expand:disabled {
    cursor: default;
    opacity: 0.4;
  }
  .trend-modal-hint {
    margin: 0 0 24px;
    color: var(--ui-text-muted);
  }
  @media (prefers-reduced-motion: reduce) {
    .trend-expand {
      transition: none;
    }
  }
</style>
