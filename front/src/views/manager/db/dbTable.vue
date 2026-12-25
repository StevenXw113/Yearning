<template>
  <a-card class="source-list-card">
    <div class="source-list-toolbar">
      <DBTableSearch @search="search" />
      <a-button
        class="source-refresh"
        :aria-label="$t('common.refresh')"
        @click="refresh"
        ><template #icon><ReloadOutlined /></template
      ></a-button>
    </div>
    <c-table
      ref="tbl"
      :tbl-ref="tblRef"
      :bordered="false"
      row-key="source_id"
      :scroll="{ x: 1080 }"
    >
      <template #bodyCell="{ column, text, record }">
        <template v-if="column.dataIndex === 'action'">
          <a-space v-if="props.access?.admin" size="small">
            <a-button
              type="primary"
              size="small"
              ghost
              @click="fillInfo(record)"
            >
              {{ $t('common.profile') }}</a-button
            >
            <a-popconfirm
              :title="$t('db.delete.tips')"
              @confirm="deleteSource(record.source_id).then(() => tbl.manual())"
            >
              <a-button type="primary" size="small" danger ghost
                >{{ $t('common.delete') }}
              </a-button>
            </a-popconfirm>
          </a-space>
          <span v-else>只读</span>
        </template>
        <template v-if="column.dataIndex === 'source'"
          ><span class="source-name">{{ text }}</span></template
        >
        <template v-if="column.dataIndex === 'ip'">
          <span class="source-address" :title="sourceAddress(record)">{{
            sourceAddress(record) || '—'
          }}</span>
        </template>
        <template v-if="column.dataIndex === 'db_type'">
          <span>{{ dbTypeLabel(text) }}</span>
        </template>
        <template v-if="column.dataIndex === 'environment_tag'">
          <a-tag
            v-if="record.environment_tag"
            :color="record.is_production ? 'red' : 'blue'"
          >
            {{ record.environment_tag }}
          </a-tag>
          <a-tag v-else-if="record.is_production" color="orange">
            production
          </a-tag>
          <span v-else>—</span>
        </template>
        <template v-if="column.dataIndex === 'is_query'">
          <a-tag v-if="text === 2" color="green">{{ $t('db.rw') }}</a-tag>
          <a-tag v-if="text === 1" color="blue">{{ $t('db.r') }}</a-tag>
          <a-tag v-if="text === 0" color="orange">{{ $t('db.w') }}</a-tag>
        </template>
      </template>
    </c-table>
  </a-card>

  <DBModal ref="modal" :idc="idc" :rules="rules" @edited="refresh"></DBModal>
</template>

<script lang="ts" setup>
  import {
    DBExpr,
    Source,
    DBParams,
    getSourceList,
    deleteSource,
    dbTypeLabel,
  } from '@/apis/db';
  import type { Access } from '@/apis/access';
  import DBModal from './dbModal.vue';
  import { sourceAddress } from './connection';

  import DBTableSearch from './dbTableSearch.vue';
  import { ref, reactive, onMounted } from 'vue';
  import { ReloadOutlined } from '@ant-design/icons-vue';
  import { tableRef } from '@/components/table';
  import { useI18n } from 'vue-i18n';
  import { CustomRule, getCustomRulesList } from '@/apis/rules';

  const { t } = useI18n();

  const props = defineProps<{access?:Access}>();
  const rules = ref([] as CustomRule[]);

  const tblRef = reactive<tableRef>({
    col: [
      { title: t('common.table.name'), dataIndex: 'source', width: 270 },
      { title: t('common.table.db_type'), dataIndex: 'db_type' },
      { title: t('common.table.env'), dataIndex: 'idc', width: 170 },
      { title: t('db.addr'), dataIndex: 'ip', width: 230 },
      {
        title: t('db.environment.tag'),
        dataIndex: 'environment_tag',
        width: 130,
      },
      { title: t('common.table.type'), dataIndex: 'is_query' },
      {
        title: t('common.action'),
        dataIndex: 'action',
        width: 160,
        fixed: 'right',
      },
    ],
    data: [] as Source[],
    pageCount: 0,
    expr: {
      source: '',
      ip: '',
      idc: '',
      is_query: -1,
    } as DBExpr,
    fn: async (expr: DBParams) => {
      const { data } = await getSourceList(expr);
      tblRef.data = data.payload.data;
      tblRef.pageCount = data.payload.page;
    },
  });

  const modal = ref();

  const tbl = ref();

  const idc = ref([] as string[]);

  const search = (vl: DBExpr) => {
    tblRef.expr = vl;
    tbl.value.manual(true);
  };

  const fillInfo = (vl: Source) => {
    modal.value.fillInfo(vl);
  };

  // 刷新列表:编辑弹窗保存后本组件自行调用;新建表单提交后由父组件(db.vue)中继调用
  const refresh = () => {
    tbl.value?.manual();
  };

  defineExpose({
    refresh,
  });

  onMounted(async () => {
    const { data } = await getCustomRulesList();
    rules.value = data.payload;
  });
</script>

<style scoped>
  .source-name {
    font-weight: 500;
    color: var(--ui-text);
  }
  .source-address {
    display: block;
    max-width: 230px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
    color: var(--ui-text-muted);
    font-size: 12px;
    overflow-wrap: anywhere;
  }
  .source-list-toolbar {
    display: flex;
    align-items: flex-start;
    flex-wrap: wrap;
    gap: 12px;
    margin-bottom: 20px;
  }
  .source-list-toolbar :deep(.source-filters) {
    flex: 1;
    margin-bottom: 0;
  }
  .source-refresh {
    margin-top: 28px;
  }
</style>
