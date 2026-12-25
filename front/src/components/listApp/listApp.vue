<template>
  <div class="source-browser">
    <div class="source-toolbar">
      <label class="source-label" :for="'source-picker-' + type">{{
        $t('order.apply.searchSource')
      }}</label>
      <a-select
        :id="'source-picker-' + type"
        class="source-picker"
        :value="selected"
        option-label-prop="title"
        show-search
        allow-clear
        :placeholder="$t('order.apply.searchSource')"
        :filter-option="filterOption"
        :loading="loading"
        :disabled="!options.length"
        @change="selectSource"
      >
        <template #suffixIcon><SearchOutlined v-if="!selected" /></template>
        <a-select-option
          v-if="selected"
          value=""
          :label="$t('order.apply.allSources')"
          >{{ $t('order.apply.allSources') }}</a-select-option
        >
        <a-select-option
          v-for="item in options"
          :key="item.source_id"
          :value="item.source_id"
          :label="sourceLabel(item)"
          :title="item.source"
          >{{ sourceLabel(item) }}</a-select-option
        >
      </a-select>
      <slot
        v-if="type === 'change' && source.some((item) => item.batch_allowed)"
        name="batch"
      />
    </div>
    <a-alert
      v-if="loadError"
      show-icon
      type="error"
      :message="$t('db.list.failed')"
    >
      <template #action
        ><a-button size="small" @click="loadSources">{{
          $t('common.refresh')
        }}</a-button></template
      >
    </a-alert>
    <a-skeleton v-else-if="loading" :title="false" :paragraph="{ rows: 3 }" />
    <a-empty
      v-else-if="!source.length"
      :description="$t('order.apply.noSource')"
    />
    <a-list
      v-else
      class="source-list"
      :split="false"
      :data-source="source"
      row-key="source_id"
      :pagination="{
        current: page,
        defaultPageSize: 20,
        hideOnSinglePage: true,
        onChange: changePage,
      }"
    >
      <template #renderItem="{ item }"
        ><a-list-item
          ><RouterLink
            class="source-card"
            :to="{
              path: props.type !== 'query' ? '/apply/order' : '/apply/query',
              query: {
                ...(props.type === 'query' ? { type: props.id } : {}),
                idc: item.idc,
                source: item.source,
                source_id: item.source_id,
                db_type: item.db_type,
                access: item.access,
              },
            }"
          >
            <span class="source-card-icon" aria-hidden="true">
              <img
                v-if="databaseIcon(item.db_type)"
                :src="databaseIcon(item.db_type)"
                alt=""
              />
              <DatabaseOutlined v-else />
            </span>
            <div class="source-card-content">
              <strong :title="item.source">{{ item.source }}</strong>
              <div class="source-card-meta">
                <span
                  v-if="sourceEngine(item.db_type)"
                  class="source-card-type"
                >
                  {{ sourceEngine(item.db_type)?.name
                  }}{{ item.access ? ' · ' + item.access.toUpperCase() : '' }}
                </span>
                <span class="source-card-environment" :title="item.idc || '—'">
                  {{ item.idc || '—' }}
                </span>
              </div>
            </div>
            <RightOutlined
              class="source-card-action"
              aria-hidden="true"
            /> </RouterLink></a-list-item
      ></template>
    </a-list>
  </div>
</template>
<script lang="ts" setup>
  import {
    DatabaseOutlined,
    RightOutlined,
    SearchOutlined,
  } from '@ant-design/icons-vue';
  import { computed, onMounted, ref } from 'vue';
  import { RouterLink } from 'vue-router';
  import { ISource, querySourceList } from '@/apis/source';
  import { dbTypeDescriptor, loadDBTypes } from '@/apis/db';
  import mysqlIcon from '@/assets/database/mysql.svg';
  import redisIcon from '@/assets/database/redis.svg';
  import mongodbIcon from '@/assets/database/mongodb.svg';
  import postgresIcon from '@/assets/database/postgresql.svg';
  import dorisIcon from '@/assets/database/doris.svg';

  const databaseIcons: Record<string, string> = {
    mysql: mysqlIcon,
    redis: redisIcon,
    mongodb: mongodbIcon,
    postgres: postgresIcon,
    doris: dorisIcon,
  };
  const sourceEngine = (type?: number) =>
    type == null ? undefined : dbTypeDescriptor(type);
  const sourceLabel = (item: ISource) =>
    [
      item.source,
      sourceEngine(item.db_type)?.name,
      item.access?.toUpperCase(),
      item.idc,
    ]
      .filter(Boolean)
      .join(' · ');
  const databaseIcon = (type?: number) =>
    databaseIcons[sourceEngine(type)?.kind ?? ''];
  const props = defineProps<{
    type: string;
    id?: number;
    isExport?: boolean;
    directOnly?: boolean;
  }>();
  const emit = defineEmits<{ loaded: [count: number] }>();
  const filterOption = (
    input: string,
    option: { value: string; label?: string },
  ) =>
    (option.label ?? option.value)
      .toLowerCase()
      .includes(input.trim().toLowerCase());
  const selected = ref<string>();
  const options = ref<ISource[]>([]);
  const source = computed(() =>
    selected.value
      ? options.value.filter((item) => item.source_id === selected.value)
      : options.value,
  );
  const page = ref(1);
  const changePage = (value: number) => {
    page.value = value;
  };
  const selectSource = (value?: string) => {
    selected.value = value || undefined;
    page.value = 1;
  };
  const loading = ref(true);
  const loadError = ref(false);
  const loadSources = async () => {
    loading.value = true;
    loadError.value = false;
    try {
      const { data } = await querySourceList(props.type === 'query' ? 'query_access' : props.type);
      if (data.code !== 1200 || !Array.isArray(data.payload))
        throw new Error('Data sources unavailable');
      options.value = Array.from(
        new Map(data.payload.filter((item) => !props.directOnly || item.test_exempt).map((item) => [item.source_id, item])).values(),
      );
      emit('loaded', options.value.length);
    } catch {
      loadError.value = true;
      options.value = [];
    } finally {
      loading.value = false;
    }
  };
  onMounted(() => {
    // Keep source selection available with generic icons if the catalog fails.
    void loadDBTypes().catch(() => undefined);
    void loadSources();
  });
</script>
<style scoped>
  .source-browser {
    container: sources / inline-size;
  }
  .source-toolbar {
    padding-inline: 4px;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    margin-bottom: 20px;
  }
  .source-label {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .source-picker :deep(.ant-select-clear) {
    opacity: 1;
    display: grid;
    place-items: center;
    width: 28px;
    height: 28px;
    margin-top: -14px;
    inset-inline-end: 4px;
    font-size: 15px;
    color: var(--ui-text-muted);
  }
  .source-picker {
    min-width: 0;
    flex: 1 1 260px;
    max-width: 360px;
  }
  .source-picker :deep(.ant-select-selector) {
    min-height: 40px;
    align-items: center;
  }
  .source-picker :deep(.ant-select-selection-placeholder),
  .source-picker :deep(.ant-select-arrow) {
    color: var(--ui-text-muted);
  }
  .source-list :deep(.ant-list-items) {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 16px;
  }
  .source-list :deep(.ant-list-item) {
    min-width: 0;
    padding: 0;
    border: 0;
  }
  .source-card {
    display: flex;
    align-items: center;
    gap: 16px;
    width: 100%;
    height: 100%;
    min-height: 100px;
    min-width: 0;
    padding: 18px 20px;
    background: var(--ui-surface);
    color: var(--ui-text);
    border: 1px solid var(--ui-border);
    border-radius: 12px;
    transition: border-color 160ms ease;
  }
  .source-card:hover,
  .source-card:focus-visible {
    color: var(--ui-text);
    border-color: var(--ui-focus);
  }
  .source-card:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: -3px;
  }
  .source-card-icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 36px;
    height: 36px;
    color: var(--ui-text-muted);
    font-size: 26px;
  }
  .source-card-icon img {
    width: 32px;
    height: 32px;
    object-fit: contain;
  }
  .source-card-content {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .source-card-content strong {
    display: block;
    font-size: 15px;
    line-height: 1.5;
    font-weight: 600;
  }
  .source-card-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 2px 10px;
    margin-top: 6px;
    font-size: 13px;
    line-height: 1.5;
    color: var(--ui-text-muted);
  }
  .source-card-type {
    font-weight: 500;
  }
  .source-card-environment {
    min-width: 0;
  }
  .source-card-action {
    flex-shrink: 0;
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  .source-card:hover .source-card-action,
  .source-card:focus-visible .source-card-action {
    color: var(--ui-focus);
  }
  @container sources (min-width:1750px) {
    .source-list :deep(.ant-list-items) {
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }
  }
  @container sources (max-width:1099px) {
    .source-list :deep(.ant-list-items) {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @container sources (max-width:760px) {
    .source-toolbar {
      gap: 12px;
      margin-bottom: 16px;
    }
    .source-picker {
      max-width: none;
      flex-basis: 100%;
    }
    .source-picker :deep(.ant-select-selector) {
      min-height: 44px;
    }
    .source-list :deep(.ant-list-items) {
      gap: 12px;
    }
    .source-card {
      padding: 16px;
      gap: 12px;
      min-height: 88px;
    }
  }
  @container sources (max-width:639px) {
    .source-list :deep(.ant-list-items) {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .source-card {
      transition: none;
    }
  }
</style>
