<template>
  <div class="library">
    <div class="filters">
      <a-input
        v-model:value="search"
        :placeholder="t('query.library.search')"
        :aria-label="t('query.library.search')"
        allow-clear
        @keydown.esc="search = ''"
      >
        <template #prefix><SearchOutlined /></template>
      </a-input>
      <div class="scopes">
        <a-select
          v-model:value="sourceId"
          show-search
          allow-clear
          option-filter-prop="label"
          :options="sources"
          :aria-label="t('common.table.source')"
          :placeholder="t('query.library.sources')"
          :dropdown-match-select-width="false"
          @change="schema = undefined"
        />
        <a-select
          v-model:value="schema"
          show-search
          allow-clear
          option-filter-prop="label"
          :options="schemas"
          :aria-label="t('common.table.schema')"
          :placeholder="t('query.library.schemas')"
          :dropdown-match-select-width="false"
        />
      </div>
    </div>
    <div v-if="!matches.length" class="empty" role="status">
      <template v-if="search || sourceId || schema">
        <p>{{ t('query.library.none') }}</p>
        <a-button type="link" @click="reset">{{
          t('query.search.clear')
        }}</a-button>
      </template>
      <p v-else>{{
        t(saved ? 'query.favorites.empty' : 'query.history.empty')
      }}</p>
    </div>
    <ul v-else class="queries">
      <li
        v-for="({ entry, favorite }, index) in pageItems"
        :key="`${entry.createdAt}-${index}`"
      >
        <div class="row">
          <span class="context" :title="context(entry)">{{
            context(entry)
          }}</span>
          <a-button
            type="text"
            size="small"
            class="star"
            :aria-pressed="!!favorite"
            :title="
              t(favorite ? 'query.favorites.remove' : 'query.favorites.add')
            "
            :aria-label="
              t(favorite ? 'query.favorites.remove' : 'query.favorites.add')
            "
            @click="emit('toggle', entry, !!favorite)"
          >
            <template #icon
              ><StarFilled v-if="favorite" /><StarOutlined v-else
            /></template>
          </a-button>
        </div>
        <form
          v-if="editing === entry"
          class="row rename"
          @submit.prevent="rename(entry)"
        >
          <a-input
            v-model:value="title"
            :maxlength="80"
            :aria-label="t('query.favorites.name')"
            :placeholder="t('query.favorites.name')"
            @keydown.esc="editing = undefined"
          />
          <a-button
            size="small"
            type="text"
            html-type="submit"
            :disabled="!title.trim()"
            :aria-label="t('common.save')"
            :title="t('common.save')"
            ><template #icon><CheckOutlined /></template
          ></a-button>
          <a-button
            size="small"
            type="text"
            :aria-label="t('common.cancel')"
            :title="t('common.cancel')"
            @click="editing = undefined"
            ><template #icon><CloseOutlined /></template
          ></a-button>
        </form>
        <strong v-else-if="favorite?.title" :title="favorite.title">{{
          favorite.title
        }}</strong>
        <a-tooltip
          :mouse-enter-delay="0.45"
          placement="right"
          :title="entry.sql"
        >
          <button
            type="button"
            class="history-entry"
            @click="copyHistory(entry.sql)"
            :aria-label="t('common.copy') + ': ' + entry.sql"
            ><code>{{ entry.sql }}</code></button
          >
        </a-tooltip>
        <div class="row actions">
          <time :title="new Date(entry.createdAt).toLocaleString()">{{
            date.format(entry.createdAt)
          }}</time>
          <a-button
            v-if="saved"
            type="text"
            size="small"
            :title="t('query.favorites.rename')"
            :aria-label="t('query.favorites.rename')"
            @click="edit(entry, $event)"
            ><template #icon><EditOutlined /></template
          ></a-button>
          <a-button
            type="text"
            size="small"
            :title="t('common.copy')"
            :aria-label="t('common.copy')"
            @click="copyHistory(entry.sql)"
            ><template #icon><CopyOutlined /></template
          ></a-button>
          <a-button
            type="link"
            size="small"
            :title="t('query.library.insertHint')"
            @click="emit('insert', entry)"
            >{{ t('query.library.insert') }}</a-button
          >
        </div>
      </li>
    </ul>
    <a-pagination
      v-if="matches.length > pageSize"
      v-model:current="page"
      :page-size="pageSize"
      :total="matches.length"
      simple
      size="small"
    />
    <small v-if="saved" class="note">{{ t('query.favorites.local') }}</small>
  </div>
</template>

<script lang="ts" setup>
  import {
    CheckOutlined,
    CloseOutlined,
    CopyOutlined,
    EditOutlined,
    SearchOutlined,
    StarFilled,
    StarOutlined,
  } from '@ant-design/icons-vue';
  import { App } from 'ant-design-vue';
  import { useClipboard } from '@vueuse/core';
  import { computed, nextTick, ref, shallowRef, watch } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { QueryEntry } from '@/store/module/order';
  import { sameQuery } from './library';

  const props = defineProps<{
    entries: QueryEntry[];
    favorites: QueryEntry[];
    saved?: boolean;
  }>();
  const emit = defineEmits<{
    toggle: [entry: QueryEntry, saved: boolean];
    insert: [entry: QueryEntry];
    rename: [entry: QueryEntry, title: string];
  }>();
  const { message } = App.useApp();
  const { copy } = useClipboard({ legacy: true });
  const { t, locale } = useI18n();
  const date = computed(
    () =>
      new Intl.DateTimeFormat(locale.value.replace('_', '-'), {
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
      }),
  );
  const search = ref('');
  const sourceId = ref<string>();
  const schema = ref<string>();
  const page = ref(1);
  const pageSize = 10;
  const editing = shallowRef<QueryEntry>();
  const title = ref('');
  const context = (entry: QueryEntry) =>
    [entry.source, entry.schema].filter(Boolean).join(' / ');
  const sources = computed(() =>
    Array.from(
      new Map(props.entries.map((item) => [item.sourceId, item.source])),
      ([value, label]) => ({ value, label }),
    ),
  );
  const inSource = computed(() =>
    props.entries.filter(
      (item) => !sourceId.value || item.sourceId === sourceId.value,
    ),
  );
  const schemas = computed(() =>
    Array.from(
      new Set(inSource.value.map((item) => item.schema).filter(Boolean)),
      (value) => ({ value, label: value }),
    ),
  );
  const matches = computed(() => {
    const term = search.value.trim().toLowerCase();
    return inSource.value
      .filter((item) => !schema.value || item.schema === schema.value)
      .map((entry) => ({
        entry,
        favorite: props.saved
          ? entry
          : props.favorites.find((item) => sameQuery(item, entry)),
      }))
      .filter(
        ({ entry, favorite }) =>
          !term ||
          [entry.sql, favorite?.title, context(entry)].some((text) =>
            text?.toLowerCase().includes(term),
          ),
      );
  });
  const pageItems = computed(() =>
    matches.value.slice((page.value - 1) * pageSize, page.value * pageSize),
  );
  watch([search, sourceId, schema], () => {
    page.value = 1;
  });
  watch(matches, (items) => {
    page.value = Math.min(page.value, Math.ceil(items.length / pageSize) || 1);
  });
  const reset = () => {
    search.value = '';
    sourceId.value = undefined;
    schema.value = undefined;
  };
  const edit = async (entry: QueryEntry, event: MouseEvent) => {
    const row = (event.currentTarget as HTMLElement).closest('li');
    editing.value = entry;
    title.value = entry.title || '';
    await nextTick();
    row?.querySelector<HTMLInputElement>('.rename input')?.select();
  };
  const rename = (entry: QueryEntry) => {
    if (!title.value.trim()) return;
    emit('rename', entry, title.value.trim());
    editing.value = undefined;
  };
  const copyHistory = async (sql: string) => {
    try {
      await copy(sql);
      message.success({ key: 'query-library', content: t('query.copied') });
    } catch {
      message.error(t('query.copy.failed'));
    }
  };
</script>

<style scoped>
  .library {
    display: flex;
    flex-direction: column;
    gap: 10px;
    height: 100%;
    padding-bottom: 12px;
  }
  .filters,
  .scopes,
  .row {
    display: flex;
    gap: 8px;
  }
  .filters {
    flex-direction: column;
  }
  .scopes .ant-select {
    flex: 1;
    min-width: 0;
  }
  .filters :deep(.ant-input-prefix),
  .filters :deep(input::placeholder),
  .filters :deep(.ant-select-selection-placeholder),
  .context,
  .empty,
  time,
  .note {
    color: var(--ui-text-muted);
  }
  .queries {
    flex: 1;
    min-height: 0;
    overflow: auto;
    list-style: none;
    margin: 0;
    padding: 0 3px;
  }
  .queries li {
    padding: 10px 0;
  }
  .queries li + li {
    border-top: 1px solid var(--ui-border);
  }
  .row {
    align-items: center;
    gap: 4px;
  }
  .context,
  time,
  .note {
    font-size: 12px;
  }
  .context,
  strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .context,
  time {
    margin-right: auto;
  }
  .star[aria-pressed='true'] {
    color: var(--ui-focus);
  }
  strong {
    display: block;
  }
  .history-entry {
    display: block;
    width: 100%;
    padding: 4px 0;
    border: 0;
    background: none;
    text-align: left;
    cursor: copy;
    color: var(--ui-text);
  }
  .history-entry:hover,
  .history-entry:focus-visible {
    color: var(--ui-focus);
  }
  code {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    overflow: hidden;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
    font:
      13px/1.6 Consolas,
      monospace;
  }
  .actions {
    flex-wrap: wrap;
  }
  .actions :deep(.ant-btn-link) {
    padding-inline: 4px;
  }
  .empty {
    color: var(--ui-text-muted);
    text-align: center;
    padding: 24px 8px;
  }
  .empty p {
    margin: 0;
  }
  .note {
    line-height: 1.6;
  }
  @media (max-width: 767px) {
    .library {
      height: auto;
      min-height: 100%;
    }
    .queries {
      overflow: visible;
    }
    .row :deep(.ant-btn) {
      min-width: 36px;
      height: 36px;
    }
  }
</style>
