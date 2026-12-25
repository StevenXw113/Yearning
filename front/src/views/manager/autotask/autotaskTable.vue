<template>
  <section class="task-list" :aria-label="$t('auto.title')">
    <form class="tools" role="search" @submit.prevent="search">
      <a-input
        ref="searchBox"
        class="keyword"
        v-model:value="filters.text"
        :placeholder="t('auto.search.tips')"
        :aria-label="t('auto.search.tips')"
        allow-clear
        @change="scheduleSearch"
        @press-enter="submitSearch"
        ><template #prefix><SearchOutlined /></template
      ></a-input>
      <a-select
        v-model:value="filters.tp"
        :aria-label="t('auto.type')"
        :placeholder="t('auto.allTypes')"
        :options="taskTypes"
        :dropdown-match-select-width="250"
        :list-height="340"
        show-search
        option-filter-prop="label"
        allow-clear
        @change="search"
      />
      <a-select
        v-model:value="filters.status"
        :aria-label="t('common.table.state')"
        :placeholder="t('auto.allStates')"
        :options="[
          { value: 1, label: t('auto.enabled') },
          { value: 0, label: t('auto.disabled') },
        ]"
        allow-clear
        @change="search"
      />
      <a-button v-if="filtered" class="reset" type="link" @click="reset">{{
        t('auto.clear')
      }}</a-button>
      <a-button
        class="reload"
        :aria-label="t('common.refresh')"
        :title="t('common.refresh')"
        :loading="loading"
        @click="load"
        ><template #icon><ReloadOutlined /></template
      ></a-button>
    </form>
    <a-alert v-if="failed" type="error" show-icon :message="t('auto.failed')"
      ><template #action
        ><a-button size="small" @click="load">{{
          t('common.retryLoad')
        }}</a-button></template
      ></a-alert
    >
    <a-empty
      v-else-if="!rows.length && !loading"
      class="empty"
      :description="t(filtered ? 'auto.noMatch' : 'auto.empty')"
      ><a-button v-if="filtered" @click="reset">{{ t('auto.clear') }}</a-button
      ><a-button v-else @click="newTask">{{
        t('auto.create')
      }}</a-button></a-empty
    >
    <a-spin v-else :spinning="loading" :delay="150">
      <table :aria-label="t('auto.title')" :aria-busy="loading">
        <thead
          ><tr
            ><th>{{ t('auto.edit.name') }}</th
            ><th>{{ t('common.table.source') }}</th
            ><th>{{ t('auto.target') }}</th
            ><th class="limit">{{ t('auto.limit') }}</th
            ><th class="state">{{ t('common.table.state') }}</th
            ><th class="actions">{{ t('common.action') }}</th></tr
          ></thead
        >
        <tbody :inert="loading">
          <tr class="task-row" v-for="row in rows" :key="row.id">
            <th scope="row"
              ><strong>{{ row.name }}</strong
              ><small>{{ typeLabel(row.tp) }}</small></th
            >
            <td class="source"
              ><span>{{ row.source }}</span
              ><small>{{ row.idc }}</small></td
            >
            <td class="target"
              ><span>{{ row.data_base }}</span
              ><small>{{ row.table }}</small></td
            >
            <td class="limit"
              ><span class="mobile-label">{{ t('auto.limit') }}</span
              >{{
                row.affect_rows
                  ? row.affect_rows.toLocaleString()
                  : t('auto.none')
              }}</td
            >
            <td class="state"
              ><div
                ><a-switch
                  :checked="row.status === 1"
                  :aria-label="
                    actionLabel(
                      row.status ? 'auto.disable' : 'auto.enable',
                      row,
                    )
                  "
                  @change="ask(row, row.status ? 'disable' : 'enable')"
                /><span>{{
                  t(row.status ? 'auto.enabled' : 'auto.disabled')
                }}</span></div
              ></td
            >
            <td class="actions"
              ><div
                ><a-button
                  type="link"
                  :aria-label="actionLabel('common.edit', row)"
                  @click="editor?.open(row)"
                  >{{ t('common.edit') }}</a-button
                ><a-button
                  type="text"
                  danger
                  :aria-label="actionLabel('common.delete', row)"
                  @click="ask(row, 'remove')"
                  >{{ t('common.delete') }}</a-button
                ></div
              ></td
            >
          </tr>
        </tbody>
      </table>
      <a-skeleton
        v-if="loading && !rows.length"
        class="skeleton"
        :title="false"
        :paragraph="{ rows: 3 }"
      />
    </a-spin>
    <footer v-if="total && !failed"
      ><span role="status">{{ t('auto.count', { n: total }) }}</span
      ><a-pagination
        :current="current"
        :page-size="pageSize"
        :total="total"
        :disabled="loading"
        size="small"
        show-less-items
        show-size-changer
        @change="changePage"
    /></footer>
  </section>
  <AutotaskModal :operations="operations" ref="editor" @success="saved" />
  <a-modal
    v-if="pending"
    open
    :title="t('auto.' + pending.action)"
    :ok-text="t('auto.' + pending.action)"
    :ok-button-props="{ danger: pending.action === 'remove' }"
    :confirm-loading="busy"
    :cancel-button-props="{ disabled: busy }"
    :mask-closable="!busy"
    :closable="!busy"
    :keyboard="!busy"
    @cancel="!busy && (pending = undefined)"
    @ok="confirm"
  >
    <div class="confirm-target"
      ><strong>{{ pending.task.name }}</strong
      ><p
        >{{ typeLabel(pending.task.tp) }} · {{ pending.task.idc }} /
        {{ pending.task.source }} / {{ pending.task.data_base }}.{{
          pending.task.table
        }}</p
      ></div
    >
    <p
      >{{ t('auto.' + pending.action + 'Hint') }}
      <template v-if="pending.action === 'enable'">{{
        t('auto.scope')
      }}</template></p
    >
    <a-alert v-if="actionError" type="error" show-icon :message="actionError" />
  </a-modal>
</template>
<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { ReloadOutlined, SearchOutlined } from '@ant-design/icons-vue';
  import { antdFeedback } from '@/config/antdApp';
  import {
    type AutoTaskExpr,
    type SavedTask,
    type TaskOperation,
    operationGroups,
    getAutoTaskList,
    updateAutoTask,
    deleteAutoTask,
  } from '@/apis/autotask';
  import AutotaskModal from './autotaskModal.vue';
  const { t } = useI18n();
  const operations = ref<TaskOperation[]>([]);
  const taskTypes = computed(() => operationGroups(operations.value, t));
  const typeLabel = (tp: number) =>
    operations.value.find((item) => item.value === tp)?.label ??
    t('auto.unknown');
  const editor = ref<InstanceType<typeof AutotaskModal>>();
  const searchBox = ref<{ focus: () => void }>();
  const filters = reactive<AutoTaskExpr>({ text: '' });
  const filtered = computed(
    () => !!filters.text || filters.status != null || filters.tp != null,
  );
  const rows = ref<SavedTask[]>([]),
    total = ref(0),
    current = ref(1),
    pageSize = ref(10);
  const loading = ref(false),
    failed = ref(false);
  let revision = 0,
    timer: ReturnType<typeof setTimeout>;
  async function load() {
    clearTimeout(timer);
    const id = ++revision;
    loading.value = true;
    failed.value = false;
    try {
      const { data } = await getAutoTaskList({
        current: current.value,
        pageSize: pageSize.value,
        expr: { ...filters, text: filters.text.trim() },
      });
      if (id !== revision) return;
      if (data.code !== 1200 || !data.payload?.operations?.length)
        throw new Error('tasks');
      operations.value = data.payload.operations;
      total.value = data.payload.page;
      const last = Math.max(1, Math.ceil(total.value / pageSize.value));
      if (current.value > last) {
        current.value = last;
        await load();
        return;
      }
      rows.value = data.payload.data || [];
    } catch {
      if (id === revision) {
        failed.value = true;
        rows.value = [];
        total.value = 0;
      }
    } finally {
      if (id === revision) loading.value = false;
    }
  }
  function search() {
    current.value = 1;
    void load();
  }
  function submitSearch(event: KeyboardEvent) {
    if (event.isComposing) return;
    event.preventDefault();
    search();
  }
  function scheduleSearch(event: InputEvent) {
    if (event?.isComposing) return;
    clearTimeout(timer);
    revision++;
    loading.value = true;
    timer = setTimeout(search, 280);
  }
  function reset() {
    Object.assign(filters, { text: '', status: undefined, tp: undefined });
    search();
    searchBox.value?.focus();
  }
  function changePage(page: number, size: number) {
    current.value = size === pageSize.value ? page : 1;
    pageSize.value = size;
    void load();
  }
  function newTask() {
    editor.value?.open();
  }
  function saved(created: boolean) {
    if (created) reset();
    else void load();
  }
  const actionLabel = (key: string, row: SavedTask) =>
    t('auto.rowAction', { action: t(key), name: row.name });
  type Action = 'enable' | 'disable' | 'remove';
  const pending = ref<{ task: SavedTask; action: Action }>();
  const busy = ref(false),
    actionError = ref('');
  function ask(task: SavedTask, action: Action) {
    actionError.value = '';
    pending.value = { task, action };
  }
  async function confirm() {
    if (busy.value || !pending.value) return;
    const { task, action } = pending.value;
    busy.value = true;
    actionError.value = '';
    try {
      const { data } =
        action === 'remove'
          ? await deleteAutoTask(task.task_id)
          : await updateAutoTask('active', {
              ...task,
              status: action === 'enable' ? 1 : 0,
            });
      if (data.code !== 1200) {
        actionError.value = data.text || t('auto.saveFailed');
        return;
      }
      if (data.text) antdFeedback.message.success(data.text);
      pending.value = undefined;
      void load();
    } catch {
      actionError.value = t('auto.saveFailed');
    } finally {
      busy.value = false;
    }
  }
  onMounted(load);
  onBeforeUnmount(() => {
    clearTimeout(timer);
    revision++;
  });
  defineExpose({ newTask });
</script>
<style scoped>
  .task-list {
    container-type: inline-size;
    background: var(--ui-surface);
    color: var(--ui-text);
    border: 1px solid var(--ui-border);
    border-radius: var(--ui-radius);
    overflow: hidden;
  }
  .tools,
  footer,
  .actions div,
  .state div {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }
  .tools,
  footer,
  .skeleton {
    padding: 18px 20px;
  }
  .tools .keyword {
    flex: 1;
    min-width: 190px;
    max-width: 380px;
  }
  .tools .ant-select {
    width: 154px;
  }
  .reset {
    padding-inline: 4px;
  }
  .reload {
    margin-left: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
    overflow-wrap: anywhere;
    text-align: left;
  }
  th,
  td {
    padding: 15px 10px;
    font-weight: 400;
    text-align: inherit;
    border-bottom: 1px solid var(--ui-border);
  }
  th:first-child {
    padding-left: 20px;
  }
  thead th {
    background: var(--ui-surface-2);
    padding-block: 11px;
    font-weight: 500;
  }
  thead th,
  small,
  footer,
  .mobile-label {
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  small {
    display: block;
    margin-top: 4px;
  }
  strong {
    font-weight: 600;
  }
  .task-row:hover,
  .task-row:focus-within {
    background: var(--ui-row-hover);
  }
  .limit {
    width: 124px;
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .state {
    width: 142px;
    padding-left: 24px;
  }
  .state div {
    flex-wrap: nowrap;
    gap: 8px;
  }
  .state span {
    font-size: 13px;
  }
  .actions {
    width: 142px;
    text-align: center;
    padding-right: 16px;
  }
  .actions div {
    justify-content: center;
    gap: 2px;
  }
  .actions .ant-btn {
    padding-inline: 8px;
  }
  .actions .ant-btn-dangerous:not(:hover, :focus-visible) {
    color: var(--ui-text-muted);
  }
  footer {
    justify-content: space-between;
    padding-block: 14px;
  }
  .empty {
    margin: 48px 12px;
  }
  .mobile-label {
    display: none;
  }
  .confirm-target {
    overflow-wrap: anywhere;
    margin-top: 18px;
  }
  .confirm-target p {
    color: var(--ui-text-muted);
    margin-top: 6px;
  }
  @container (max-width:900px) {
    thead {
      position: absolute;
      clip-path: inset(50%);
      width: 1px;
      height: 1px;
      overflow: hidden;
    }
    table,
    tbody {
      display: block;
    }
    .task-row {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
      gap: 12px 16px;
      align-items: center;
      padding: 14px 16px;
      border-bottom: 1px solid var(--ui-border);
    }
    .task-row:first-child {
      border-top: 1px solid var(--ui-border);
    }
    .task-row :is(th, td) {
      padding: 0;
      border: 0;
      width: auto;
      text-align: left;
      min-width: 0;
    }
    .state {
      grid-column: 3;
      grid-row: 1;
      justify-self: end;
    }
    .actions {
      grid-column: 3;
      grid-row: 2;
      justify-self: end;
    }
    .actions .ant-btn {
      min-height: 40px;
    }
    .mobile-label {
      display: block;
      margin-bottom: 4px;
    }
    .tools,
    footer {
      padding: 14px 16px;
    }
  }
  @container (max-width:740px) {
    .tools {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
      gap: 8px;
    }
    .tools .keyword {
      grid-column: 1/3;
      max-width: none;
      min-width: 0;
    }
    .reload {
      grid-area: 1/3;
    }
    .tools .ant-select {
      width: 100%;
    }
    .tools:not(:has(.reset)) .ant-select:last-of-type {
      grid-column: 2/4;
    }
    .task-row {
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 14px 10px;
    }
    .state {
      grid-column: 2;
      grid-row: 1;
    }
    .actions {
      grid-column: 2;
      grid-row: 3;
    }
    .source {
      grid-column: 1;
      grid-row: 2;
    }
    .target {
      grid-column: 2;
      grid-row: 2;
      max-width: 40cqw;
      justify-self: end;
    }
    .actions .ant-btn {
      min-height: 44px;
      min-width: 44px;
    }
    .tools,
    footer,
    .task-row {
      padding: 12px;
    }
  }
  @container (max-width:460px) {
    .task-row {
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 10px;
    }
    .task-row :is(.source, .target) {
      grid-column: 1/-1;
      grid-row: auto;
      justify-self: stretch;
      max-width: none;
      display: flex;
      gap: 4px 8px;
      flex-wrap: wrap;
      align-items: baseline;
    }
    .task-row small {
      margin-top: 0;
    }
    .task-row .target {
      display: block;
    }
    .target small {
      display: inline;
      color: inherit;
      font-size: inherit;
    }
    .target small:before {
      content: '.';
    }
    .actions {
      grid-row: 4;
    }
    .mobile-label {
      display: inline;
      margin-right: 6px;
    }
    .tools {
      grid-template-columns: repeat(2, minmax(0, 1fr)) 40px;
    }
    .tools:has(.reset) .reset {
      grid-area: 3/1/4/4;
      justify-self: start;
      height: 32px;
    }
    .tools .ant-select:last-of-type {
      grid-column: 2/4;
    }
  }
</style>
