<template>
  <a-form
    class="source-filters"
    layout="vertical"
    :model="expr"
    @finish="search"
  >
    <a-form-item :label="$t('common.table.name')"
      ><a-input
        v-model:value="expr.source"
        allow-clear
        :placeholder="$t('db.search.name')"
        ><template #prefix><SearchOutlined /></template></a-input
    ></a-form-item>
    <a-form-item :label="$t('common.table.env')"
      ><a-select
        v-model:value="expr.idc"
        :options="[
          { value: '', label: $t('common.all') },
          ...idc.map((value) => ({ value, label: value })),
        ]"
    /></a-form-item>
    <template v-if="advanced">
      <a-form-item :label="$t('db.addr')"
        ><a-input
          v-model:value="expr.ip"
          allow-clear
          :placeholder="$t('db.search.address')"
      /></a-form-item>
      <a-form-item :label="$t('common.table.type')"
        ><a-select v-model:value="expr.is_query"
          ><a-select-option :value="-1">{{ $t('common.all') }}</a-select-option
          ><a-select-option :value="2">{{ $t('db.rw') }}</a-select-option
          ><a-select-option :value="0">{{ $t('db.w') }}</a-select-option
          ><a-select-option :value="1">{{
            $t('db.r')
          }}</a-select-option></a-select
        ></a-form-item
      >
    </template>
    <div class="source-filter-actions"
      ><a-button type="primary" html-type="submit">{{
        $t('common.search')
      }}</a-button
      ><a-button @click="reset">{{ $t('common.reset') }}</a-button
      ><a-button
        type="text"
        :aria-expanded="advanced"
        @click="advanced = !advanced"
        >{{ advanced ? $t('common.pick') : $t('common.moreFilters')
        }}<UpOutlined v-if="advanced" /><DownOutlined v-else /></a-button
    ></div>
  </a-form>
</template>
<script lang="ts" setup>
  import type { DBExpr } from '@/apis/db';
  import { useCommonStore } from '@/store';
  import { reactive, ref, computed } from 'vue';
  import {
    SearchOutlined,
    UpOutlined,
    DownOutlined,
  } from '@ant-design/icons-vue';
  const commonStore = useCommonStore();
  const advanced = ref(false);
  const emit = defineEmits<{ search: [expr: DBExpr] }>();
  const expr = reactive<DBExpr>({ idc: '', ip: '', source: '', is_query: -1 });
  const idc = computed(() => commonStore.idc);
  const search = () => emit('search', { ...expr });
  const reset = () => {
    Object.assign(expr, { idc: '', ip: '', source: '', is_query: -1 });
    search();
  };
</script>
<style scoped>
  .source-filters {
    display: flex;
    align-items: flex-end;
    gap: 12px 16px;
    flex-wrap: wrap;
    padding: 0 0 20px;
    margin-bottom: 20px;
    border-bottom: 1px solid var(--ui-border);
  }
  .source-filters :deep(.ant-form-item) {
    flex: 0 1 210px;
    margin: 0;
    min-width: 140px;
  }
  .source-filters :deep(.ant-form-item-label) {
    padding-bottom: 6px;
  }
  .source-filters :deep(.ant-form-item-label > label) {
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  .source-filters :deep(.ant-select) {
    width: 100%;
  }
  .source-filter-actions {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }
  @media (max-width: 767px) {
    .source-filters :deep(.ant-form-item) {
      flex: 1 1 100%;
    }
    .source-filter-actions {
      width: 100%;
    }
  }
</style>
