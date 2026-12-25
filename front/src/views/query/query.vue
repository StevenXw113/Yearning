<template>
  <a-spin :spinning="spinning" :delay="180">
    <header class="query-toolbar">
      <a-button
        type="text"
        :aria-label="t('common.back')"
        :title="t('common.back')"
        @click="$router.go(-1)"
      >
        <template #icon><ArrowLeftOutlined /></template>
      </a-button>
      <div class="source">
        <strong :title="source">{{ source }}</strong>
        <span>{{
          [dbTypeDescriptor(dbType)?.name, route.query.idc]
            .filter(Boolean)
            .join(' · ')
        }}</span>
      </div>
      <a-button v-if="!isOnly" type="link" @click="ss?.turnState()">
        <template #icon><SwapOutlined /></template>{{ t('query.query.switch') }}
      </a-button>
      <div class="session-actions">
        <a-button
          :aria-expanded="!hide"
          aria-controls="query-explorer"
          :title="toggleLabel"
          @click="hide = !hide"
        >
          <template #icon
            ><MenuUnfoldOutlined v-if="hide" /><MenuFoldOutlined v-else
          /></template>
          {{ toggleLabel }}
        </a-button>
        <a-popconfirm :title="t('query.query.end.tips')" @confirm="undo">
          <a-button danger type="text"
            ><template #icon><PoweroffOutlined /></template
            >{{ t('query.query.end') }}</a-button
          >
        </a-popconfirm>
      </div>
    </header>
    <div class="query-workspace" :class="{ collapsed: hide }">
      <aside v-show="!hide" id="query-explorer">
        <a-tabs
          v-model:activeKey="tool"
          class="explorer-tabs"
          :tab-bar-gutter="16"
        >
          <a-tab-pane key="tree">
            <template #tab
              ><DatabaseOutlined />{{ t('common.table.schema') }}</template
            >
            <Tree :key="sourceId" @show-table-ref="showTableRef" />
          </a-tab-pane>
          <a-tab-pane key="history">
            <template #tab
              ><HistoryOutlined />{{ t('common.history') }}</template
            >
            <History
              :key="owner"
              :entries="history"
              :favorites="favorites"
              @insert="insert"
              @toggle="toggle"
            />
          </a-tab-pane>
          <a-tab-pane key="favorites">
            <template #tab><StarOutlined />{{ t('query.favorites') }}</template>
            <History
              :key="owner"
              saved
              :entries="favorites"
              :favorites="favorites"
              @insert="insert"
              @toggle="toggle"
              @rename="rename"
            />
          </a-tab-pane>
        </a-tabs>
      </aside>
      <section class="query-main">
        <a-tabs v-model:activeKey="feat" class="mode-tabs">
          <a-tab-pane key="edit">
            <template #tab><CodeOutlined />{{ t('query.query') }}</template>
            <a-tabs
              v-model:activeKey="activeKey"
              type="editable-card"
              size="small"
              @edit="onEdit"
            >
              <a-tab-pane
                v-for="pane in panes"
                :key="pane.key"
                :tab="t('query.sheet', { number: pane.key })"
                :closable="pane.closable"
              >
                <Input
                  ref="editors"
                  @sent="record"
                  @save="save"
                  :hbase="dbType === 5"
                  :redis="dbType === 3"
                  :id="`query-editor-${pane.key}`"
                  @on-change="fetchFields"
                />
              </a-tab-pane>
            </a-tabs>
          </a-tab-pane>
          <a-tab-pane v-if="dbType !== 5" key="table" force-render>
            <template #tab
              ><KeyOutlined v-if="dbType === 3" /><TableOutlined v-else />{{
                dbType === 3 ? t('query.keytab') : t('query.table')
              }}</template
            >
            <div v-if="!tableShown" class="preview-empty">
              <KeyOutlined v-if="dbType === 3" /><TableOutlined v-else />
              <p>{{
                t(dbType === 3 ? 'query.redis.tips' : 'query.table.tips')
              }}</p>
              <a-button
                v-if="hide || tool !== 'tree'"
                @click="
                  hide = false;
                  tool = 'tree';
                "
                >{{ t('query.tree.open') }}</a-button
              >
            </div>
            <Table
              @sent="record"
              :key="sourceId"
              id="tblInfo"
              ref="tbl"
              :height="540"
            />
          </a-tab-pane>
        </a-tabs>
      </section>
    </div>
  </a-spin>
  <Switch v-if="!isOnly" ref="ss" />
</template>

<script lang="ts" setup>
  import { wsHeartbeat } from '@/socket';
  import History from './history.vue';
  import Tree from './tree.vue';
  import Input from './input.vue';
  import Table from './table.vue';
  import { useQueryLibrary } from './library';
  import type { QueryEntry } from '@/store/module/order';
  import Switch from './switch.vue';
  import { computed, nextTick, onMounted, ref, watch } from 'vue';
  import { useUserStore, useCommonStore } from '@/store';
  import {
    ArrowLeftOutlined,
    SwapOutlined,
    MenuFoldOutlined,
    MenuUnfoldOutlined,
    PoweroffOutlined,
    HistoryOutlined,
    DatabaseOutlined,
    StarOutlined,
    TableOutlined,
    KeyOutlined,
    CodeOutlined,
  } from '@ant-design/icons-vue';
  import { checkIsQuery, queryUndoOrder } from '@/apis/query';
  import router from '@/router';
  import { useRoute } from 'vue-router';
  import { useSqlCompletion } from '@/components/editor/impl';
  import { useMediaQuery, useWebSocket } from '@vueuse/core';
  import { checkSchema } from '@/lib';
  import { COMMON_URI } from '@/config/request';
  import { App } from 'ant-design-vue';
  import { useI18n } from 'vue-i18n';

  import { dbCatalogEmpty, dbTypeDescriptor, loadDBTypes } from '@/apis/db';
  import type { Preview } from './preview';
  const { message } = App.useApp();
  const panes = ref([{ key: '1', closable: false }]);
  const activeKey = ref('1');
  const { t } = useI18n();
  const hide = ref(false);
  const compact = useMediaQuery('(max-width: 767px)');
  const toggleLabel = computed(() =>
    t(hide.value ? 'query.sidebar.open' : 'query.sidebar.close'),
  );
  const newTabIndex = ref(1);
  const feat = ref('edit');
  const tool = ref('tree');
  const tbl = ref<InstanceType<typeof Table>>();

  const isOnly = ref(true);
  const direct = ref(false);
  const editors = ref<InstanceType<typeof Input>[]>([]);
  const ss = ref<InstanceType<typeof Switch>>();

  const userStore = useUserStore();
  const commonStore = useCommonStore();

  const route = useRoute();

  const sourceId = computed(() => String(route.query.source_id || ''));
  const source = computed(() => String(route.query.source || sourceId.value));
  const dbType = computed(() => Number(route.query.db_type) || 0);
  const { owner, history, favorites, record, save, toggle, rename } =
    useQueryLibrary(sourceId, source);
  const insert = async (entry: QueryEntry) => {
    feat.value = 'edit';
    if (compact.value) hide.value = true;
    await nextTick();
    const editor = editors.value.find(
      (pane) => pane.id === 'query-editor-' + activeKey.value,
    );
    editor?.insertQuery(entry.sql);
    if (
      entry.sourceId !== sourceId.value ||
      entry.schema !== commonStore.schema
    )
      message.warning(t('query.library.context'));
  };
  const tableShown = ref(false);
  const {
    nonFields,
    register: registerCompletion,
    dispose: disposeCompletion,
  } = useSqlCompletion();

  const spinning = computed(() => commonStore.spinning);

  const onEdit = (targetKey: string, action: string) => {
    if (action === 'add') {
      add();
    } else {
      remove(targetKey);
    }
  };

  const showTableRef = (preview: Preview) => {
    if (!preview.sql || spinning.value || !tbl.value) return;
    tbl.value.runResults(preview.schema, preview.sql, preview);
    tableShown.value = true;
    feat.value = 'table';
    if (compact.value) hide.value = true;
  };

  const add = () => {
    activeKey.value = String(++newTabIndex.value);
    panes.value.push({ key: activeKey.value, closable: true });
  };

  const remove = (targetKey: string) => {
    const index = panes.value.findIndex((pane) => pane.key === targetKey);
    if (index < 1) return;
    panes.value.splice(index, 1);
    if (activeKey.value === targetKey)
      activeKey.value = panes.value[index - 1].key;
  };

  const undo = async () => {
    if (direct.value) { router.go(-1); return; }
    const { data } = await queryUndoOrder();
    if (data.code === 1200) router.go(-1);
  };

  const initQuery = (source_id: string) => {
    const sock = useWebSocket(
      `${checkSchema()}${COMMON_URI}/query/results?source_id=${source_id}`,
      {
        autoClose: false,
        autoReconnect: {
          retries: 3,
          delay: 1000,
          onFailed() {
            message.error(t('query.ws.error'));
          },
        },
        // 查询与 ping 共用服务端串行消息队列，慢查询期间不要堆积心跳。
        heartbeat: wsHeartbeat({
          canPing: () => !spinning.value,
          pongTimeout: 30_000,
        }),
        protocols: [userStore.account.token],
      },
    );

    commonStore.QUERY_CONN(sock);
    return sock.close;
  };

  // SQL 补全:字段级(带 schema)注册时并入 nonFields 里缓存的库/表名词条
  const fetchFields = () => {
    if (dbType.value === 5 || dbType.value === 3) return;
    registerCompletion(
      route.query.source_id as string,
      commonStore.schema,
      true,
      nonFields.value,
    );
  };

  watch(
    sourceId,
    (id, _, onCleanup) => {
      let current = true;
      isOnly.value = true;
      direct.value = false;
      if (id) void checkIsQuery(id).then(({ data }) => {
        if (!current || data.code !== 1200) return;
        direct.value = !!data.payload.test_exempt;
        isOnly.value = data.payload.status && !direct.value;
      }).catch(() => undefined);
      feat.value = 'edit';
      tool.value = 'tree';
      tableShown.value = false;
      commonStore.SET_DISABLED_SPINNING();
      const close = initQuery(id);
      if (dbType.value !== 5 && dbType.value !== 3)
        registerCompletion(id, id, false, []);
      onCleanup(() => {
        current = false;
        disposeCompletion();
        close();
        commonStore.SET_DISABLED_SPINNING();
      });
    },
    { immediate: true },
  );

  onMounted(async () => {
    if (dbCatalogEmpty.value) void loadDBTypes();
  });
</script>

<style scoped>
  .query-toolbar,
  .source,
  .session-actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .query-toolbar {
    margin-bottom: 16px;
    flex-wrap: wrap;
  }
  .session-actions {
    margin-left: auto;
    flex-wrap: wrap;
  }
  .source {
    min-width: 0;
    gap: 12px;
    max-width: 40%;
  }
  .source strong {
    font-size: 18px;
    font-weight: 600;
    color: var(--ui-text);
  }
  .source span {
    color: var(--ui-text-muted);
  }
  .source > * {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .query-toolbar :deep(.ant-btn-link) {
    padding-inline: 4px;
  }
  .query-workspace {
    display: grid;
    grid-template-columns: clamp(312px, 25%, 390px) minmax(0, 1fr);
    min-height: max(520px, calc(100dvh - 124px));
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 12px;
  }
  .query-workspace.collapsed {
    grid-template-columns: minmax(0, 1fr);
  }
  #query-explorer {
    min-width: 0;
    border-right: 1px solid var(--ui-border);
    padding: 0 14px;
    contain: size;
  }
  .query-main {
    min-width: 0;
    padding: 0 20px 18px;
  }
  .explorer-tabs {
    height: 100%;
  }
  .explorer-tabs :deep(.ant-tabs-tab .anticon) {
    margin-inline-end: 5px;
  }
  .explorer-tabs :deep(.ant-tabs-content-holder) {
    min-height: 0;
  }
  .explorer-tabs :deep(.ant-tabs-content),
  .explorer-tabs :deep(.ant-tabs-tabpane) {
    height: 100%;
  }
  .explorer-tabs :deep(.ant-tabs-tabpane) {
    overflow: auto;
  }
  .mode-tabs > :deep(.ant-tabs-nav),
  .explorer-tabs > :deep(.ant-tabs-nav) {
    margin-bottom: 14px;
    min-height: 52px;
  }
  .preview-empty {
    display: grid;
    justify-items: center;
    align-content: center;
    min-height: 300px;
    color: var(--ui-text-muted);
    text-align: center;
  }
  .preview-empty > .anticon {
    font-size: 28px;
  }
  @media (max-width: 1200px) {
    .source {
      max-width: 65%;
    }
    .session-actions {
      flex-basis: 100%;
    }
  }
  @media (max-width: 767px) {
    .query-workspace {
      grid-template-columns: minmax(0, 1fr);
      min-height: 0;
    }
    #query-explorer {
      height: min(43dvh, 360px);
      min-height: 240px;
      border-right: none;
      border-bottom: 1px solid var(--ui-border);
      padding: 0 12px;
    }
    .query-main {
      padding: 0 12px 12px;
    }
    .session-actions {
      gap: 4px;
    }
    .session-actions :deep(.ant-btn) {
      padding-inline: 7px;
      min-height: 40px;
    }
    .session-actions :deep(.ant-btn .anticon + span) {
      margin-inline-start: 4px;
    }
    .source {
      flex: 1;
      display: block;
    }
    .source > * {
      display: block;
    }
    .source span {
      font-size: 12px;
    }
    .source strong {
      font-size: 16px;
    }
  }
</style>
