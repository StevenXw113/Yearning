<template>
  <main class="home-dashboard">
    <header class="workspace-welcome">
      <div class="identity"
        ><h1>{{ t('common.home.workspace') }}</h1
        ><span v-if="name">{{ t('common.home.welcome', { name }) }}</span></div
      >
      <RouterLink v-if="hasRole('auditor')" to="/manager/policy">{{
        t('menu.manage.policy')
      }}</RouterLink>
      <div class="welcome-actions">
        <a-button
          class="start-query"
          :type="canChange ? 'default' : 'primary'"
          @click="start('query')"
          ><template #icon><SearchOutlined /></template
          >{{ t('common.home.startQuery') }}</a-button
        >
        <a-button
          v-if="canChange"
          class="start-change"
          type="primary"
          @click="start('change')"
          ><template #icon><PlusOutlined /></template
          >{{ t('common.home.startChange') }}</a-button
        >
      </div>
    </header>
    <div class="dashboard-grid">
      <section
        class="dashboard-panel personal-panel"
        aria-labelledby="personal-heading"
        :aria-busy="bannerLoading"
      >
        <div class="panel-heading"
          ><h2 id="personal-heading">{{ t('common.home.myWork') }}</h2
          ><span class="period-label">{{ windowLabel }}</span></div
        >
        <a-skeleton v-if="bannerLoading" active :paragraph="{ rows: 6 }" />
        <div v-else-if="bannerError" class="dashboard-error" role="status">
          <ExclamationCircleOutlined aria-hidden="true" />
          <span>{{ t('common.home.metricsError') }}</span>
          <a-button type="link" @click="getBanner">{{
            t('common.bash.sourceRanking.retry')
          }}</a-button>
        </div>
        <WorkList
          v-else-if="banner"
          :banner="banner"
          :can-review="canReview"
          :can-change="canChange"
        />
      </section>
      <aside class="dashboard-side">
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

        <section
          class="dashboard-panel overview"
          aria-labelledby="overview-heading"
          :aria-busy="bannerLoading"
        >
          <div class="panel-heading"
            ><h2 id="overview-heading">{{ t('common.home.overview') }}</h2></div
          >
          <component
            v-for="metric in overview"
            :is="metric.to ? RouterLink : 'div'"
            :key="metric.key"
            v-bind="metric.to ? { to: metric.to } : {}"
            class="metric-row"
          >
            <component :is="metric.icon" aria-hidden="true" />
            <span
              >{{ metric.label
              }}<small
                v-if="metric.key === 'order' || metric.key === 'query'"
                class="metric-period"
                >{{ t('common.home.allTime') }}</small
              ></span
            >
            <strong class="metric-value">{{
              formatCount(metric.value)
            }}</strong>
            <RightOutlined v-if="metric.to" aria-hidden="true" />
          </component>
        </section>
      </aside>
      <section
        class="dashboard-panel trend-panel"
        aria-labelledby="trend-heading"
        :aria-busy="bannerLoading"
      >
        <div class="panel-heading"
          ><div
            ><h2 id="trend-heading">{{ t('common.home.trend') }}</h2></div
          ><button
            class="trend-expand"
            type="button"
            :aria-label="t('common.home.expandTrend')"
            :title="t('common.home.expandTrend')"
            aria-haspopup="dialog"
            :aria-expanded="trendExpanded"
            :disabled="bannerLoading || bannerError"
            @click="trendExpanded = true"
            ><FullscreenOutlined class="panel-icon" aria-hidden="true"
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
  import { RouterLink, useRouter } from 'vue-router';
  import { useI18n } from 'vue-i18n';
  import {
    RightOutlined,
    DatabaseOutlined,
    FileTextOutlined,
    SearchOutlined,
    TeamOutlined,
    FullscreenOutlined,
    NotificationOutlined,
    ExclamationCircleOutlined,
  } from '@ant-design/icons-vue';
  import { PlusOutlined } from '@ant-design/icons-vue';
  import WorkList from './workList.vue';
  import { useMenuStore, useUserStore } from '@/store';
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
  const name = computed(
    () => userStore.account.real_name || userStore.account.user,
  );
  const menu = useMenuStore();
  const router = useRouter();
  const isAdmin = computed(
    () => banner.value?.roles?.includes('system_admin') ?? false,
  );
  const hasRole = (role: string) =>
    isAdmin.value || Boolean(banner.value?.roles?.includes(role));
  const canReview = computed(() => hasRole('approver'));
  const canChange = computed(() => hasRole('developer'));
  function start(tab: 'query' | 'change') {
    menu.CHANGE_ACTIVE_TABS(tab);
    router.push('/apply/list');
  }
  const overview = computed(() => [
    {
      key: 'order',
      label: t('common.home.changeOrders'),
      value: banner.value?.order,
      icon: FileTextOutlined,
      to: canReview.value ? '/server/order/audit/list' : undefined,
    },
    {
      key: 'query',
      label: t('common.home.queryOrders'),
      value: banner.value?.query,
      icon: SearchOutlined,
      to: isAdmin.value ? '/server/query/list' : undefined,
    },
    {
      key: 'source',
      label: t('common.table.source'),
      value: banner.value?.source,
      icon: DatabaseOutlined,
      to: isAdmin.value ? '/manager/db' : undefined,
    },
    {
      key: 'user',
      label: t('common.home.members'),
      value: banner.value?.user,
      icon: TeamOutlined,
      to: isAdmin.value ? '/manager/members' : undefined,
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
  .home-dashboard {
    color: var(--ui-text);
    max-width: 1600px;
    margin-inline: auto;
  }
  .workspace-welcome,
  .identity,
  .welcome-actions {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }
  .workspace-welcome {
    justify-content: space-between;
    margin-bottom: 20px;
  }
  .identity {
    color: var(--ui-text-muted);
    margin-right: auto;
    gap: 4px 16px;
    overflow-wrap: anywhere;
  }
  h1,
  h2 {
    margin: 0;
    color: var(--ui-text);
    font-weight: 600;
    line-height: 1.45;
  }
  h1 {
    font-size: 24px;
  }
  h2 {
    font-size: 17px;
  }
  .workspace-welcome a {
    color: var(--ui-focus);
    padding: 8px;
  }
  .workspace-welcome a:hover {
    text-decoration: underline;
  }
  .welcome-actions .ant-btn {
    min-height: 38px;
  }
  .dashboard-grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr) clamp(300px, 29vw, 410px);
    gap: 20px;
    align-items: start;
  }
  .personal-panel {
    align-self: stretch;
    display: flex;
    flex-direction: column;
  }
  .period-label,
  .metric-period {
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  .dashboard-side {
    display: grid;
    gap: 16px;
    min-width: 0;
  }
  .dashboard-side > section {
    min-width: 0;
  }
  .dashboard-grid > :deep(.source-ranking) {
    min-width: 0;
    overflow: hidden;
  }
  .overview .panel-heading,
  .personal-panel .panel-heading {
    margin-bottom: 10px;
  }
  .overview {
    padding-bottom: 12px;
    display: grid;
    grid-template-rows: auto repeat(4, 1fr);
  }
  .metric-row {
    display: grid;
    grid-template-columns: 18px minmax(0, 1fr) auto 12px;
    gap: 10px;
    align-items: center;
    min-height: 42px;
    color: var(--ui-text-muted);
    font-size: 14px;
  }
  .metric-row + .metric-row {
    border-top: 1px solid var(--ui-border);
  }
  a.metric-row:hover,
  a.metric-row:hover strong {
    color: var(--ui-focus);
  }
  .metric-row :last-child.anticon {
    font-size: 11px;
  }
  .metric-value {
    color: var(--ui-text);
    font-size: 17px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .board-content {
    max-height: 168px;
    overflow: auto;
  }
  .board-panel .board-empty {
    padding: 0;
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

  @media (min-width: 1151px) {
    .dashboard-side {
      align-self: stretch;
      grid-template-rows: auto 1fr;
    }
  }
  @media (max-width: 1150px) {
    .dashboard-grid {
      grid-template-columns: minmax(0, 1fr);
      gap: 16px;
    }
    .dashboard-side {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @media (max-width: 680px) {
    .dashboard-side {
      grid-template-columns: minmax(0, 1fr);
    }
    .dashboard-panel {
      padding: 16px;
    }
    .workspace-welcome {
      margin-bottom: 16px;
    }
    .welcome-actions {
      gap: 8px;
      width: 100%;
    }
    .welcome-actions .ant-btn {
      padding-inline: 8px;
      flex: 1;
      min-height: 44px;
    }
    .workspace-welcome a {
      padding-inline: 0;
    }
    h1 {
      font-size: 22px;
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
  @media (prefers-reduced-motion: reduce) {
    .trend-expand {
      transition: none;
    }
  }
  .metric-period {
    margin-left: 8px;
    font-size: 12px;
    font-weight: 400;
  }
</style>
