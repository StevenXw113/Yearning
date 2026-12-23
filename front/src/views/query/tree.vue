<template>
  <a-input-search
    v-model:value="searchValue"
    style="margin-bottom: 8px"
    :placeholder="$t('common.search')"
  />
  <a-alert
    v-if="dbType === 3"
    type="info"
    show-icon
    message="Redis 键树是有预算的 SCAN 抽样，可能截断；数据库列表可能由 keyspace 推断，不代表完整快照。"
    style="margin-bottom: 8px"
  />
  <a-spin :spinning="spinning">
    <a-tree
      v-model:expandedKey="expandedKeys"
      :auto-expand-parent="autoExpandParent"
      :tree-data="gData"
      :height="props.height"
      style="overflow: auto"
      show-icon
      @expand="onLoadData"
    >
      <template #switcherIcon="{ dataRef }">
        <hdd-outlined v-if="dataRef.meta === 'Schema'" />
      </template>
      <template #title="{ title, meta, key: treeKey }">
        <a-dropdown :trigger="['contextmenu']">
          <template v-if="title !== undefined">
            <span v-if="title.indexOf(searchValue) > -1">
              {{ title.substr(0, title.indexOf(searchValue)) }}
              <span style="color: #f50">{{ searchValue }}</span>
              {{
                title.substr(title.indexOf(searchValue) + searchValue.length)
              }}
            </span>
            <span v-else>{{ title }}</span>
          </template>
          <template #overlay>
            <a-menu v-if="meta === 'Table'">
              <a-menu-item
                v-if="dbType !== 5"
                key="1"
                @click="showTableData(treeKey)"
              >
                {{
                  dbType === 3 ? $t('query.show.key') : $t('query.show.table')
                }}</a-menu-item
              >
              <!-- Redis 的「结构」就是类型/TTL/大小，已在查看数据时一并给出 -->
              <a-menu-item
                v-if="dbType !== 3"
                key="2"
                @click="showTableArch(treeKey)"
              >
                {{ $t('query.show.arch') }}</a-menu-item
              >
            </a-menu>
          </template>
        </a-dropdown>
      </template>
    </a-tree>
  </a-spin>
  <a-modal
    v-model:open="fieldsOpen"
    :title="fieldsTitle"
    :footer="null"
    width="740px"
  >
    <a-table
      :data-source="fields"
      :columns="fieldColumns"
      :pagination="false"
      size="small"
    />
  </a-modal>
</template>

<script lang="ts" setup>
  import { inspectObject } from '@/apis/objects';
  import { onMounted, ref, watch } from 'vue';
  import { queryRedisKey, querySchemaList, queryTable } from '@/apis/query';
  import { onBeforeRouteUpdate, useRoute } from 'vue-router';
  import { HddOutlined } from '@ant-design/icons-vue';
  import { useCommonStore } from '@/store';
  import { TreeNodeProps } from 'ant-design-vue/lib/vc-tree';
  import { App } from 'ant-design-vue';
  import i18n from '@/lang';

  const { message } = App.useApp();
  const { t } = i18n.global;

  const props = withDefaults(defineProps<{ height?: number }>(), {
    height: 700,
  });

  const emit = defineEmits(['showTableRef']);

  const route = useRoute();

  const searchValue = ref<string>('');

  const commonStore = useCommonStore();

  const expandedKeys = ref<string[]>([]);

  const autoExpandParent = ref<boolean>(false);

  const spinning = ref(false);

  const gData = ref<TreeNodeProps[]>([]);

  const schema = ref('');

  watch(searchValue, (value) => {
    let expanded: string[] = [];
    gData.value.forEach((item: any) => {
      // 下钻失败或没有表时，children 可能为空。
      if (item.children?.length && item.children[0].key !== undefined) {
        item.children.forEach((el: any) => {
          if (el.title?.indexOf(value) > -1) {
            if (expanded.indexOf(item.title) == -1) expanded.push(item.title);
          }
        });
      }
    });
    expandedKeys.value = expanded;
    searchValue.value = value;
    autoExpandParent.value = false;
  });

  const onLoadData = async (_keys: string, { expanded, node }: any) => {
    if (expanded) {
      if (node.dataRef.meta === 'Table') {
        return;
      }
      // 展开时同步选库，右键操作需要当前库名。
      schema.value = node.dataRef.title;
      spin();
      try {
        const { data } = await queryTable(
          route.query.source_id as string,
          node.dataRef.title,
        );
        const tables = data.payload?.table || [];
        gData.value.filter((item: any) => {
          if (item.key === node.dataRef.key) {
            item.children = tables;
          }
        });
      } finally {
        spin();
      }
    }
  };

  const spin = () => {
    spinning.value = !spinning.value;
  };

  const dbType = ref(0);

  const showTableData = async (key: string) => {
    if (dbType.value === 5) return;
    if (dbType.value === 3) {
      // Redis 按键类型选择只读命令，避免 WRONGTYPE。
      const { data } = await queryRedisKey(
        commonStore.queryInfo.source_id,
        schema.value,
        key,
      );
      if (data.code !== 1200) {
        message.error(data.text);
        return;
      }
      if (!data.payload?.sql) {
        message.warning(`键 ${key} 不存在或已过期`);
        return;
      }
      emit('showTableRef', {
        source_id: commonStore.queryInfo.source_id,
        schema: schema.value,
        sql: data.payload.sql,
        extras: redisKeyMeta(data.payload),
      });
      return;
    }
    emit('showTableRef', {
      source_id: commonStore.queryInfo.source_id,
      schema: schema.value,
      sql:
        dbType.value === 2
          ? JSON.stringify({ find: key, limit: 20 })
          : dbType.value === 1
            ? // PostgreSQL：双引号保留标识符大小写，依赖 SET search_path 落到当前 schema
              `SELECT * FROM "${key}"`
            : `select * from ${key}`,
    });
  };

  // 复用键元数据作为附加结果集。
  const redisKeyMeta = (d: any) => {
    const field = [
      {
        title: 'field',
        dataIndex: 'field',
        width: 140,
        fixed: 'left',
        ellipsis: true,
        resizable: true,
      },
      {
        title: 'value',
        dataIndex: 'value',
        width: 240,
        ellipsis: true,
        resizable: true,
      },
    ];
    const rows: any[] = [{ field: 'type', value: d.type }];
    if (typeof d.ttl === 'number') {
      rows.push({
        field: 'ttl',
        value:
          d.ttl === -1 ? 'no expire' : d.ttl === -2 ? 'missing' : `${d.ttl}s`,
      });
    }
    if (typeof d.size === 'number') {
      rows.push({ field: 'size', value: `${d.size} B` });
    }
    if (d.encoding) {
      rows.push({ field: 'encoding', value: d.encoding });
    }
    return [{ label: t('query.key.meta'), field, data: rows }];
  };

  const fieldsOpen = ref(false);
  const fieldsTitle = ref('');
  const fields = ref<Record<string, unknown>[]>([]);
  const fieldColumns = ['field', 'type', 'comment', 'extra'].map(
    (dataIndex) => ({ dataIndex, title: dataIndex }),
  );
  const showTableArch = async (key: string) => {
    if (dbType.value === 5) {
      const source_id = route.query.source_id as string;
      const data_base = schema.value;
      try {
        const { data } = await inspectObject({
          source_id,
          data_base,
          object: key,
          tab: 'fields',
        });
        if (source_id !== route.query.source_id) return;
        if (data.code !== 1200 || !data.payload) {
          message.error(data.text);
          return;
        }
        fields.value = data.payload.rows.map((field, i) => ({
          ...field,
          key: i,
        }));
        fieldsTitle.value = `${data_base}:${key}`;
        fieldsOpen.value = true;
      } catch {
        message.error(t('query.show.arch') + ' · HBase Thrift2');
      }
      return;
    }
    emit('showTableRef', {
      source_id: commonStore.queryInfo.source_id,
      schema: schema.value,
      sql:
        dbType.value === 2
          ? JSON.stringify({ listIndexes: key })
          : dbType.value === 1
            ? // PostgreSQL：没有 SHOW COLUMNS，用 information_schema.columns
              `SELECT column_name, data_type, is_nullable, column_default FROM information_schema.columns WHERE table_schema = '${schema.value}' AND table_name = '${key}' ORDER BY ordinal_position`
            : `SHOW COLUMNS FROM ${key}`,
    });
  };

  const initial = async (source_id: string) => {
    spin();
    try {
      const { data } = await querySchemaList(source_id);
      // 请求失败时用空数组，树组件不接受 null。
      const list = data.payload || [];
      gData.value = list;
      dbType.value = list.length > 0 ? (list[0].db_type ?? 0) : 0;
      if (list.length > 0) {
        commonStore.SET_SCHEMA_List({
          schema: list.map((item: { key: string }) => item.key),
          source: route.query.source as string,
          source_id: route.query.source_id as string,
        });
        commonStore.SET_SCHEMA(dbType.value === 5 ? list[0].key : '');
      }
    } finally {
      spin();
    }
  };

  onBeforeRouteUpdate((to) => {
    fieldsOpen.value = false;
    initial(to.query.source_id as string);
  });

  onMounted(() => {
    initial(route.query.source_id as string);
  });
</script>
