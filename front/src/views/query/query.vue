<template>
  <a-spin :spinning="spinning">
    <div class="query-toolbar">
      <a-space wrap>
        <a-button
          type="text"
          :aria-label="$t('common.back')"
          @click="$router.go(-1)"
          ><template #icon><ArrowLeftOutlined /></template
        ></a-button>
        <a-button size="small" type="primary" @click="() => (hide = !hide)">{{
          hide ? $t('common.visible') : $t('common.hide')
        }}</a-button>
        <a-button size="small" @click="m.turnState()"
          >{{ $t('common.new') }}{{ $t('common.clip') }}</a-button
        >
        <a-button v-if="!isOnly" size="small" @click="ss.turnState()">{{
          $t('query.query.switch')
        }}</a-button>
        <a-popconfirm :title="$t('query.query.end.tips')" @confirm="undo">
          <a-button size="small">{{ $t('query.query.end') }}</a-button>
        </a-popconfirm>
      </a-space>
    </div>
    <a-row :gutter="[16, 16]">
      <a-col v-show="!hide" :xs="24" :lg="6" :xl="4">
        <a-card size="small">
          <a-tabs v-model:activeKey="tool">
            <a-tab-pane key="tree" :tab="$t('common.table.schema')">
              <Tree :height="treeHeight" @show-table-ref="showTableRef"></Tree>
            </a-tab-pane>
            <a-tab-pane key="history" :tab="$t('common.history')">
              <History></History>
            </a-tab-pane>
          </a-tabs>
        </a-card>
      </a-col>
      <a-col :xs="24" :lg="hide ? 24 : 18" :xl="hide ? 24 : 20">
        <div class="query-workspace">
          <a-card ref="rightSize" size="small">
            <a-tabs v-model:activeKey="feat">
              <a-tab-pane key="edit" :tab="$t('query.query')">
                <a-tabs
                  v-model:activeKey="activeKey"
                  type="editable-card"
                  @edit="onEdit"
                >
                  <a-tab-pane
                    v-for="pane in panes"
                    :key="pane.key"
                    :tab="pane.title"
                    :closable="pane.closable"
                  >
                    <div class="editor_border">
                      <Input
                        :key="String(dbType === 5)"
                        :hbase="dbType === 5"
                        :id="pane.title"
                        @on-change="fetchFields"
                      />
                    </div>
                  </a-tab-pane>
                </a-tabs>
              </a-tab-pane>
              <!-- Redis 没有表：这个页签在 Redis 下展示的是「键数据」，标题与空态都跟着换 -->
              <a-tab-pane
                key="table"
                :tab="dbType === 3 ? $t('query.keytab') : $t('query.table')"
                force-render
              >
                <p
                  v-if="dbType === 3 && !tableShown"
                  class="input-format-hint"
                  >{{ $t('query.redis.tips') }}</p
                >
                <Table id="tblInfo" ref="tbl" :height="800"></Table>
              </a-tab-pane>
            </a-tabs>
          </a-card>
        </div>
      </a-col>
    </a-row>
  </a-spin>
  <Clip></Clip>
  <Modal ref="m"></Modal>
  <Switch ref="ss"></Switch>
</template>

<script lang="ts" setup>
  import { wsHeartbeat } from '@/socket';
  import History from './history.vue';
  import Tree from './tree.vue';
  import Input from './input.vue';
  import Table from './table.vue';
  import Clip from './clip.vue';
  import Modal from './modal.vue';
  import Switch from './switch.vue';
  import { computed, onMounted, onUnmounted, ref } from 'vue';
  import { useUserStore, useCommonStore } from '@/store';
  import { ArrowLeftOutlined } from '@ant-design/icons-vue';
  import { checkIsQuery, queryUndoOrder } from '@/apis/query';
  import router from '@/router';
  import { onBeforeRouteUpdate, useRoute } from 'vue-router';
  import { useSqlCompletion } from '@/components/editor/impl';
  import { useElementSize, useWebSocket } from '@vueuse/core';
  import { checkSchema } from '@/lib';
  import { COMMON_URI } from '@/config/request';
  import { App } from 'ant-design-vue';
  const { message } = App.useApp();
  import { useI18n } from 'vue-i18n';

  const panes = ref([{ title: 'Untitled 1', key: '1', closable: false }]);

  const activeKey = ref();

  const { t } = useI18n();

  const rightSize = ref();

  const rightHeight = useElementSize(rightSize).height;

  // 左栏那棵树的高度跟着右侧卡片走，两栏底边对齐。
  // 128 = 树上方占位（tabs 头 46 + 搜索框 40 + 卡片内边距 24 等），原值写死 700，
  // 比右侧 SQL 卡片高出一大截，左栏会比右栏长出一块。
  const treeHeight = computed(() =>
    Math.max(240, Math.round(rightHeight.value) - 128),
  );

  const hide = ref(false);

  const newTabIndex = ref(1);

  const feat = ref('edit');

  const tool = ref('tree');

  const tbl = ref();

  const isOnly = ref(true);

  const m = ref();

  const ss = ref();

  const userStore = useUserStore();
  const commonStore = useCommonStore();

  const route = useRoute();

  // 数据源类型（3 = Redis）：键数据查看的标题与空态提示按它切换
  const dbType = computed(() => parseInt(route.query.db_type as string) || 0);

  // 是否已经通过右键「查看数据」执行过命令（未执行时给引导，而不是一张空表）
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

  const showTableRef = (vl: any) => {
    // 空命令不执行：会让查询页报「SQL 不能为空」，且把页签切成一张空表
    if (!vl?.sql) {
      return;
    }
    tbl.value.runResults(vl.schema, vl.sql, vl.extras);
    tableShown.value = true;
    feat.value = 'table';
  };

  const add = () => {
    activeKey.value = `Untitled${++newTabIndex.value}`;
    panes.value.push({
      title: activeKey.value,
      key: activeKey.value,
      closable: true,
    });
  };

  const remove = (targetKey: string) => {
    let lastIndex = 0;
    panes.value.forEach((pane, i) => {
      if (pane.key === targetKey) {
        lastIndex = i - 1;
      }
    });
    panes.value = panes.value.filter((pane) => pane.key !== targetKey);
    if (panes.value.length && activeKey.value === targetKey) {
      if (lastIndex >= 0) {
        activeKey.value = panes.value[lastIndex].key;
      } else {
        activeKey.value = panes.value[0].key;
      }
    }
  };

  const undo = async () => {
    await queryUndoOrder();
    router.go(-1);
  };

  const initQuery = (source_id: string) => {
    let sock = useWebSocket(
      `${checkSchema()}${COMMON_URI}/query/results?source_id=${source_id}`,
      {
        autoReconnect: {
          retries: 3,
          delay: 1000,
          onFailed() {
            message.error(t('query.ws.error'));
          },
        },
        onDisconnected: () => {
          commonStore.SET_DISABLED_SPINNING();
        },
        heartbeat: wsHeartbeat(),
        protocols: [userStore.account.token],
      },
    );

    commonStore.QUERY_CONN(sock);
  };

  // SQL 补全:字段级(带 schema)注册时并入 nonFields 里缓存的库/表名词条
  const fetchFields = () => {
    if (dbType.value === 5) return;
    registerCompletion(
      route.query.source_id as string,
      commonStore.schema,
      true,
      nonFields.value,
    );
  };

  const initial = (source_id: string, type = dbType.value) => {
    if (type === 5) return;
    registerCompletion(source_id, source_id, false, []);
  };

  onBeforeRouteUpdate((to) => {
    disposeCompletion();
    initial(to.query.source_id as string, Number(to.query.db_type));
    initQuery(to.query.source_id as string);
  });

  onMounted(async () => {
    const { data } = await checkIsQuery();
    isOnly.value = data.payload.status;
    initQuery(route.query.source_id as string);
    initial(route.query.source_id as string);
  });

  onUnmounted(() => {
    disposeCompletion();
  });
</script>

<style scoped>
  .query-toolbar {
    margin-bottom: 20px;
  }
  .query-workspace {
    min-width: 0;
  }
</style>
