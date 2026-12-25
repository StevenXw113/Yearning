<template>
  <a-modal
    v-model:open="is_open"
    :title="$t('query.query.switch')"
    :footer="null"
  >
    <a-list
      item-layout="horizontal"
      :data-source="source"
      :row-key="(item: any) => item.source_id"
    >
      <template #renderItem="{ item }">
        <a-list-item>
          <a-list-item-meta>
            <template #title>
              <router-link
                :to="{
                  path: '/apply/query',
                  query: {
                    idc: item.idc,
                    source: item.source,
                    source_id: item.source_id,
                    // 查询页按它区分「表数据」/「键数据」，漏传会退回 SQL 口径
                    db_type: item.db_type,
                  },
                }"
                @click="is_open = false"
                replace
              >
                {{ item.source }}</router-link
              >
            </template>
          </a-list-item-meta>
        </a-list-item>
      </template>
    </a-list>
  </a-modal>
</template>

<script lang="ts" setup>
  import { ISource, querySourceList } from '@/apis/source';
  import CommonMixins from '@/mixins/common';
  import { onMounted, ref } from 'vue';

  const { is_open, turnState } = CommonMixins();

  const source = ref([] as ISource[]);

  onMounted(async () => {
    const { data } = await querySourceList('query_access');
    source.value = data.payload as ISource[];
  });

  defineExpose({
    turnState,
  });
</script>
