<template>
  <div class="source-filter"
    ><label :for="'source-picker-' + type">{{
      $t('common.table.source')
    }}</label
    ><a-select
      :id="'source-picker-' + type"
      v-model:value="selected"
      show-search
      allow-clear
      :placeholder="$t('db.search.name')"
      :filter-option="filterOption"
      @change="handleChange"
      ><a-select-option value="all">{{ $t('order.state.all') }}</a-select-option
      ><a-select-option
        v-for="item in options"
        :key="item.source"
        :value="item.source"
        >{{ item.source }}</a-select-option
      ></a-select
    ></div
  >
  <a-alert
    v-if="loadError"
    show-icon
    type="error"
    :message="$t('db.list.failed')"
    class="source-load-error"
    ><template #action
      ><a-button size="small" @click="loadSources">{{
        $t('common.refresh')
      }}</a-button></template
    ></a-alert
  >
  <a-list
    class="source-list"
    :split="false"
    :loading="loading"
    :data-source="source"
    :pagination="pagination"
  >
    <template #renderItem="{ item }"
      ><a-list-item
        ><RouterLink
          class="source-card"
          :to="{
            path: props.type !== 'query' ? '/apply/order' : '/apply/query',
            query: {
              type: props.id,
              idc: item.idc,
              source: item.source,
              source_id: item.source_id,
              db_type: item.db_type,
            },
          }"
        >
          <span class="source-card-icon" aria-hidden="true">
            <img
              v-if="databaseIcon(item.db_type)"
              :src="databaseIcon(item.db_type)"
              alt=""
            />
            <BarChartOutlined
              v-else-if="sourceEngine(item.db_type)?.kind === 'doris'"
            />
            <DatabaseOutlined v-else />
          </span>
          <div class="source-card-content">
            <strong :title="item.source">{{ item.source }}</strong>
            <div class="source-card-meta">
              <span v-if="sourceEngine(item.db_type)" class="source-card-type">
                {{ sourceEngine(item.db_type)?.name }}
              </span>
              <span class="source-card-environment" :title="item.idc || '—'">
                <span class="source-card-environment-label">{{
                  $t('common.table.env')
                }}</span>
                {{ item.idc || '—' }}
              </span>
            </div>
          </div>
          <ArrowRightOutlined
            class="source-card-action"
            aria-hidden="true"
          /> </RouterLink></a-list-item
    ></template>
  </a-list>
</template>
<script lang="ts" setup>
  import {
    DatabaseOutlined,
    ArrowRightOutlined,
    BarChartOutlined,
  } from '@ant-design/icons-vue';
  import { onMounted, ref } from 'vue';
  import { RouterLink } from 'vue-router';
  import { ISource, querySourceList } from '@/apis/source';
  import { dbTypeDescriptor, loadDBTypes } from '@/apis/db';
  import mysqlIcon from '@/assets/database/mysql.svg';
  import redisIcon from '@/assets/database/redis.svg';
  import mongodbIcon from '@/assets/database/mongodb.svg';
  import postgresIcon from '@/assets/database/postgresql.svg';

  const databaseIcons: Record<string, string> = {
    mysql: mysqlIcon,
    redis: redisIcon,
    mongodb: mongodbIcon,
    postgres: postgresIcon,
  };
  const sourceEngine = (type?: number) =>
    type == null ? undefined : dbTypeDescriptor(type);
  const databaseIcon = (type?: number) =>
    databaseIcons[sourceEngine(type)?.kind ?? ''];
  const props = defineProps<{ type: string; id: number; isExport?: boolean }>();
  const pagination = { pageSize: 20, hideOnSinglePage: true };
  const filterOption = (input: string, option: { value: string }) =>
    option.value.toLowerCase().includes(input.toLowerCase());
  const selected = ref('all');
  let tmpSource: ISource[] = [];
  const source = ref<ISource[]>([]);
  const options = ref<ISource[]>([]);
  const loading = ref(true);
  const loadError = ref(false);
  const handleChange = (value: string | undefined) => {
    source.value =
      !value || value === 'all'
        ? tmpSource
        : tmpSource.filter((item) => item.source === value);
  };
  const loadSources = async () => {
    loading.value = true;
    loadError.value = false;
    try {
      const { data } = await querySourceList(props.type);
      if (data.code !== 1200 || !Array.isArray(data.payload))
        throw new Error('Data sources unavailable');
      tmpSource = options.value = data.payload;
      handleChange(selected.value);
    } catch {
      loadError.value = true;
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
  .source-filter {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px;
    margin: 4px 0 16px;
  }
  .source-filter label {
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  .source-filter :deep(.ant-select) {
    width: 300px;
    max-width: 100%;
  }
  .source-list :deep(.ant-list-items) {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 240px), 1fr));
    gap: 12px;
  }
  .source-list :deep(.ant-list-item) {
    min-width: 0;
    padding: 0;
    border: 0;
  }
  .source-card {
    display: flex;
    align-items: center;
    gap: 12px;
    width: 100%;
    min-width: 0;
    min-height: 88px;
    height: 100%;
    padding: 14px;
    color: var(--ui-text);
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 8px;
    transition:
      border-color 160ms ease,
      background-color 160ms ease;
  }
  .source-card:hover {
    color: var(--ui-text);
    border-color: var(--ui-focus);
    background: var(--ui-surface-2);
  }
  .source-card:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: 2px;
  }
  .source-card-content {
    flex: 1;
    min-width: 0;
  }
  .source-card-content strong {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    font-size: 14px;
    line-height: 1.5;
    font-weight: 550;
    overflow-wrap: anywhere;
  }
  .source-card-icon {
    display: grid;
    place-items: center;
    flex-shrink: 0;
    width: 32px;
    height: 32px;
    color: var(--ui-focus);
    font-size: 24px;
  }
  .source-card-icon img {
    width: 28px;
    height: 28px;
    object-fit: contain;
  }
  .source-card-meta {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    column-gap: 10px;
    row-gap: 2px;
    margin-top: 5px;
    font-size: 12px;
    line-height: 1.5;
    color: var(--ui-text-muted);
  }
  .source-card-type {
    flex-shrink: 0;
    font-weight: 500;
  }
  .source-card-environment {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .source-card-environment-label {
    margin-right: 4px;
  }
  .source-card-action {
    flex-shrink: 0;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  .source-card:hover .source-card-action {
    color: var(--ui-focus);
  }
  .source-load-error {
    margin-bottom: 20px;
  }
  @media (max-width: 479px) {
    .source-filter :deep(.ant-select) {
      width: 100%;
    }
  }
</style>
