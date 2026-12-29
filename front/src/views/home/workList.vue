<template>
  <div class="work-switch" role="group" :aria-label="t('common.home.myWork')">
    <button
      v-for="item in sections"
      :key="item.key"
      type="button"
      :aria-pressed="item.key === active"
      :data-section="item.key"
      @click="select(item.key)"
      >{{ t(`common.home.${item.key}`) }}
      <span>{{ fmt(item.count) }}</span></button
    >
  </div>
  <ul
    :aria-label="t('common.home.preview')"
    v-if="rows.length"
    class="work-list"
  >
    <li
      v-for="row in rows"
      :key="row.work_id"
      :class="{ expanded: expanded === row.work_id }"
      @keydown.esc="expanded === row.work_id && closeRow()"
    >
      <div class="work-row">
        <button
          class="preview-button"
          type="button"
          :aria-expanded="expanded === row.work_id"
          :aria-controls="'preview-' + row.work_id"
          @click="toggle(row.work_id, $event)"
        >
          <RightOutlined aria-hidden="true" />
          <span class="summary">
            <span class="subject">{{
              row.text || t('common.home.noSummary')
            }}</span>
            <span class="meta"
              ><span>#{{ row.work_id }}</span
              ><span v-if="row.source" class="source">{{ row.source }}</span
              ><time>{{ row.date.slice(5, 16) }}</time></span
            >
          </span>
        </button>
        <span class="state" :class="row.tone">{{ row.label || '—' }}</span>
        <RouterLink
          class="open-order"
          :to="row.to"
          :aria-label="`${action} #${row.work_id}`"
          >{{ action }}</RouterLink
        >
      </div>
      <div
        v-show="expanded === row.work_id"
        :id="'preview-' + row.work_id"
        class="preview"
      >
        <p>{{ row.text || t('common.home.noSummary') }}</p>
        <dl>
          <div v-if="row.real_name"
            ><dt>{{ t('common.home.author') }}</dt
            ><dd>{{ row.real_name }}</dd></div
          >
          <div v-if="row.source"
            ><dt>{{ t('common.table.source') }}</dt
            ><dd>{{ row.source }}</dd></div
          >
          <div
            ><dt>{{ t('common.home.submitted') }}</dt
            ><dd>{{ row.date }}</dd></div
          >
        </dl>
      </div>
    </li>
  </ul>
  <div v-else class="work-empty" role="status"
    ><InboxOutlined aria-hidden="true" />{{
      t(current.rows ? current.empty : 'common.home.unavailable')
    }}</div
  >
  <footer class="work-footer">
    <div v-if="active === 'changes'" class="breakdown">
      <RouterLink
        v-for="(value, kind) in { DML: banner.self_dml, DDL: banner.self_ddl }"
        :key="kind"
        :to="{
          path: changePath,
          query: { type: kind === 'DML' ? '1' : '0', days },
        }"
        >{{ kind }} <strong>{{ fmt(value) }}</strong></RouterLink
      >
    </div>
    <span v-else-if="current.count > rows.length && rows.length">{{
      t('common.home.shown', { count: rows.length })
    }}</span>
    <RouterLink class="all-orders" :to="current.to"
      >{{ t(current.link) }}<RightOutlined aria-hidden="true"
    /></RouterLink>
  </footer>
</template>
<script setup lang="ts">
  import { computed, ref } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { RouterLink } from 'vue-router';
  import { InboxOutlined, RightOutlined } from '@ant-design/icons-vue';
  import type { DashboardBanner, DashboardOrder } from '@/apis/dash';
  import { changeStatus, StateQueryUsage } from '@/lib';
  import { OrderState, QueryState } from '@/types';
  const props = defineProps<{
    banner: DashboardBanner;
    canReview: boolean;
    canChange: boolean;
  }>();
  const { t, locale } = useI18n();
  const fmt = (n: number) =>
    Number.isFinite(n) ? n.toLocaleString(locale.value.replace('_', '-')) : '—';
  const changePath = '/server/order/common/list';
  const queryPath = '/server/query/list';
  const days = String(props.banner.window_days);
  const sections = computed(() => {
    const b = props.banner;
    return [
      {
        key: 'reviews',
        visible: props.canReview,
        count: b.self_audit,
        rows: b.pending_reviews,
        empty: 'common.home.noReviews',
        link: 'common.home.reviewList',
        to: { path: '/server/order/audit/list', query: { status: '2', days } },
      },
      {
        key: 'changes',
        visible: props.canChange || b.self_dml + b.self_ddl > 0,
        count: b.self_dml + b.self_ddl,
        rows: b.recent_changes,
        empty: 'common.home.noChanges',
        link: 'common.home.allChanges',
        to: { path: changePath, query: { days } },
      },
      {
        key: 'queries',
        visible: true,
        count: b.self_query,
        rows: b.recent_queries,
        empty: 'common.home.noQueries',
        link: 'common.home.allQueries',
        to: { path: queryPath, query: { scope: 'mine', days } },
      },
    ].filter((item) => item.visible);
  });
  const selected = ref('');
  const current = computed(
    () =>
      sections.value.find((item) => item.key === selected.value) ??
      sections.value.find((item) => item.count > 0) ??
      sections.value[0],
  );
  const active = computed(() => current.value.key);
  const action = computed(() =>
    t(active.value === 'reviews' ? 'common.home.review' : 'common.home.open'),
  );
  const expanded = ref<string>();
  let trigger: HTMLButtonElement | undefined;
  function select(key: string) {
    selected.value = key;
    expanded.value = undefined;
    trigger = undefined;
  }
  function closeRow() {
    expanded.value = undefined;
    trigger?.focus();
    trigger = undefined;
  }
  function toggle(id: string, event: MouseEvent) {
    if (expanded.value === id) {
      closeRow();
      return;
    }
    expanded.value = id;
    trigger = event.currentTarget as HTMLButtonElement;
  }
  function tone(row: DashboardOrder, query: boolean) {
    if (query) {
      if (row.status === QueryState.DONE) return 'neutral';
      return row.status === QueryState.REJECT ? 'negative' : 'ongoing';
    }
    if (
      ['blocked', 'unknown'].includes(row.queue_state ?? '') ||
      [OrderState.ERROR, OrderState.REJECT].includes(row.status)
    )
      return 'negative';
    if (row.status === OrderState.SUCCESS) return 'positive';
    return [OrderState.AUDIT, OrderState.PROCESS, OrderState.WAIT].includes(
      row.status,
    )
      ? 'ongoing'
      : 'neutral';
  }
  const rows = computed(() => {
    const query = active.value === 'queries';
    const tp = active.value === 'reviews' ? 'audit' : 'common';
    return (current.value.rows ?? []).map((row) => ({
      ...row,
      label: query
        ? StateQueryUsage(row.status).title
        : changeStatus({
            state: row.status,
            queueState: row.queue_state,
            needsDbaInput: row.needs_dba_input,
            sqlReady: row.sql_ready,
          }).title,
      tone: tone(row, query),
      to: query
        ? { path: queryPath, query: { scope: 'mine', work_id: row.work_id } }
        : {
            name: 'assistant/order-detail',
            params: { tp, work_id: row.work_id },
            query: { from: 'home' },
          },
    }));
  });
</script>
<style scoped>
  .work-switch,
  .work-footer,
  .breakdown,
  .meta,
  .preview dl,
  .preview dl div {
    display: flex;
    align-items: center;
  }
  .work-switch {
    gap: clamp(14px, 2vw, 32px);
    border-bottom: 1px solid var(--ui-border);
    flex-wrap: wrap;
    row-gap: 0;
  }
  button {
    padding: 0;
    cursor: pointer;
    border: 0;
    background: transparent;
    color: inherit;
    font: inherit;
  }
  .work-switch button {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: 44px;
    color: var(--ui-text-muted);
    border-bottom: 2px solid transparent;
  }
  .work-switch button[aria-pressed='true'] {
    color: var(--ui-focus);
    font-weight: 600;
    border-color: currentColor;
  }
  .work-switch button:hover,
  .work-row:hover .subject,
  .breakdown a:hover {
    color: var(--ui-focus);
  }
  .work-switch span,
  .work-footer,
  .meta,
  .preview {
    font-variant-numeric: tabular-nums;
  }
  .work-switch span {
    font-size: 13px;
  }
  .work-list {
    min-width: 0;
    list-style: none;
    padding: 0;
    margin: 0;
  }
  .work-list li {
    border-radius: 6px;
  }
  .work-list li:hover,
  .work-list li.expanded {
    background: var(--ui-row-hover);
  }
  .work-list li + li .work-row {
    border-top: 1px solid var(--ui-border);
  }
  .work-row {
    display: grid;
    align-items: center;
    grid-template-columns: minmax(0, 1fr) minmax(94px, auto) auto;
    gap: 16px;
  }
  .preview-button {
    display: flex;
    align-items: center;
    text-align: left;
    gap: 12px;
    padding: 12px 0 12px 4px;
    min-width: 0;
  }
  .preview-button > .anticon,
  .all-orders .anticon {
    font-size: 11px;
    color: var(--ui-text-muted);
  }
  .preview-button > .anticon {
    transition: transform 150ms ease;
  }
  .expanded .preview-button > .anticon {
    transform: rotate(90deg);
  }
  .summary {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    min-width: 0;
    gap: 3px;
  }
  .subject,
  .meta > span {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .subject {
    font-size: 14px;
    line-height: 21px;
    font-weight: 500;
  }
  .meta {
    min-width: 0;
    gap: 12px;
    font-size: 12px;
    color: var(--ui-text-muted);
    white-space: nowrap;
  }
  .state {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 13px;
    max-width: 145px;
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .state:before {
    content: '';
    flex: none;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--dot, var(--ui-text-muted));
  }
  .ongoing {
    --dot: var(--ui-focus);
  }
  .positive {
    --dot: #169267;
  }
  .negative {
    --dot: #d74a42;
  }
  .open-order,
  .all-orders,
  .breakdown a {
    display: inline-flex;
    align-items: center;
    min-height: 40px;
    gap: 6px;
    color: var(--ui-focus);
  }
  a:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .preview {
    padding: 0 12px 14px 27px;
    overflow-wrap: anywhere;
  }
  .preview p {
    margin: 0 0 8px;
    white-space: pre-wrap;
  }
  .preview dl,
  .preview dd {
    margin: 0;
  }
  .preview dl {
    flex-wrap: wrap;
    gap: 4px 20px;
    font-size: 13px;
  }
  .preview dl div {
    gap: 8px;
    flex-wrap: wrap;
  }
  .preview dt,
  .work-footer,
  .breakdown a,
  .work-empty {
    color: var(--ui-text-muted);
  }
  .work-empty {
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 12px;
    min-height: 150px;
    flex: 1;
  }
  .work-empty .anticon {
    font-size: 28px;
  }
  .work-footer {
    margin-top: auto;
    border-top: 1px solid var(--ui-border);
    gap: 8px;
    flex-wrap: wrap;
    padding-top: 8px;
    font-size: 13px;
  }
  .breakdown {
    gap: 16px;
  }
  .open-order {
    padding-inline: 6px;
  }
  .all-orders {
    margin-left: auto;
  }
  .all-orders .anticon {
    color: inherit;
  }
  @media (max-width: 680px) {
    .work-switch {
      column-gap: 14px;
    }
    .work-switch button {
      font-size: 13px;
      gap: 4px;
    }
    .work-row {
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 0 10px;
      padding: 6px 0;
    }
    .preview-button {
      grid-column: 1/-1;
      padding: 6px 0 0;
      gap: 8px;
    }
    .state {
      margin-left: 19px;
      max-width: none;
    }
    .meta {
      gap: 8px;
    }
    .preview {
      padding-left: 19px;
    }
    .open-order {
      min-height: 44px;
      padding-left: 12px;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .preview-button > .anticon {
      transition: none;
    }
  }
</style>
