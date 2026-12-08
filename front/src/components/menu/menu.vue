<template>
  <a-menu
    v-model:openKeys="openKeys"
    :selected-keys="selectedKey"
    :inline-collapsed="collapsed"
    class="workspace-menu"
    mode="inline"
    @click="changeMenu"
  >
    <a-menu-item key="/home">
      <HomeOutlined />
      <span>{{ $t('menu.home') }}</span>
    </a-menu-item>
    <a-menu-item key="/server/order/common/list">
      <UserOutlined />
      <span>{{ $t('menu.order.self') }}</span>
    </a-menu-item>
    <a-menu-item key="/apply">
      <ConsoleSqlOutlined />
      <span>{{ $t('menu.order.apply') }}</span>
    </a-menu-item>
    <a-menu-item
      v-if="userStore.account.is_record === 1"
      key="/comptroller/order/record"
    >
      <AreaChartOutlined />
      <span>{{ $t('menu.comptroller.title') }}</span>
    </a-menu-item>
    <a-sub-menu key="audit" :title="$t('menu.order.title')">
      <template #icon>
        <AuditOutlined />
      </template>
      <a-menu-item key="/server/order/audit/list">
        <span>{{ $t('menu.order.order') }}</span>
      </a-menu-item>
      <a-menu-item key="/server/query/list">
        <span>{{ $t('menu.order.query') }}</span>
      </a-menu-item>
    </a-sub-menu>
    <a-sub-menu
      key="manage"
      v-if="userStore.account.user === 'admin'"
      :title="$t('menu.manage')"
    >
      <template #icon>
        <CloudSyncOutlined />
      </template>
      <a-menu-item key="/manager/user">
        <UserAddOutlined />
        <span>{{ $t('menu.manage.user') }}</span>
      </a-menu-item>
      <a-menu-item key="/manager/db">
        <CloudServerOutlined />
        <span>{{ $t('menu.manage.source') }}</span>
      </a-menu-item>
      <a-menu-item key="/manager/flow">
        <PartitionOutlined />
        <span>{{ $t('menu.manage.flow') }}</span>
      </a-menu-item>
      <a-menu-item key="/manager/policy">
        <UsergroupAddOutlined />
        <span>{{ $t('menu.manage.policy') }}</span>
      </a-menu-item>
      <a-menu-item key="/manager/rules">
        <CrownOutlined />
        <span>{{ $t('menu.manage.rule') }}</span>
      </a-menu-item>
      <a-menu-item key="/manager/autotask">
        <PaperClipOutlined />
        <span>{{ $t('menu.manage.auto') }}</span>
      </a-menu-item>
      <a-menu-item key="/manager/board">
        <DotChartOutlined />
        <span>{{ $t('menu.manage.board') }}</span>
      </a-menu-item>
      <a-menu-item key="/manager/setting">
        <ToolOutlined />
        <span>{{ $t('menu.manage.setting') }}</span>
      </a-menu-item>
    </a-sub-menu>
    <a-sub-menu v-if="assistantIsAdmin" key="assistant-admin" title="AI 配置">
      <template #icon><ConsoleSqlOutlined /></template>
      <a-menu-item key="/admin/review-engine/providers"
        ><ConsoleSqlOutlined /><span>AI Provider</span></a-menu-item
      >
      <a-menu-item key="/admin/review-engine/ai-budget"
        ><DotChartOutlined /><span>AI 预算</span></a-menu-item
      >
    </a-sub-menu>
  </a-menu>
</template>

<script lang="ts" setup>
  import {
    AreaChartOutlined,
    DotChartOutlined,
    HomeOutlined,
    AuditOutlined,
    ToolOutlined,
    PaperClipOutlined,
    CloudServerOutlined,
    CloudSyncOutlined,
    UsergroupAddOutlined,
    UserAddOutlined,
    ConsoleSqlOutlined,
    PartitionOutlined,
    CrownOutlined,
    UserOutlined,
  } from '@ant-design/icons-vue';
  import { useUserStore, useMenuStore } from '@/store';
  import { computed, ref, watch } from 'vue';
  import { useRoute } from 'vue-router';
  import router from '@/router';
  import {
    activeAssistantSession,
    assistantIsAdmin,
    getAssistantSources,
  } from '@/apis/assistant';

  const emit = defineEmits(['close']);

  const userStore = useUserStore();
  const menuStore = useMenuStore();

  let permissionVersion = 0;
  watch(
    () => userStore.account?.token,
    async (token) => {
      const version = ++permissionVersion;
      assistantIsAdmin.value = false;
      activeAssistantSession.value = '';
      if (!token) return;
      try {
        const result = await getAssistantSources();
        if (version !== permissionVersion) return;
        assistantIsAdmin.value = result.is_admin === true;
      } catch {
        if (version === permissionVersion) assistantIsAdmin.value = false;
      }
    },
    { immediate: true },
  );

  const props = withDefaults(defineProps<{ collapsed?: boolean }>(), {
    collapsed: false,
  });
  const route = useRoute();
  const openKeys = ref<string[]>([]);
  const selectedKey = computed(() => {
    if (route.path.startsWith('/home')) return ['/home'];
    if (
      route.path.startsWith('/assistant') ||
      route.path.startsWith('/advisor')
    )
      return [];
    if (route.path.startsWith('/apply')) return ['/apply'];
    if (route.path.startsWith('/comptroller'))
      return ['/comptroller/order/record'];
    return [route.path];
  });
  watch(
    [() => route.path, () => props.collapsed],
    () => {
      if (props.collapsed) openKeys.value = [];
      else if (route.path.startsWith('/admin/review-engine'))
        openKeys.value = ['assistant-admin'];
      else if (route.path.startsWith('/manager')) openKeys.value = ['manage'];
      else if (
        route.path.startsWith('/server') &&
        !route.path.includes('/common/')
      )
        openKeys.value = ['audit'];
    },
    { immediate: true },
  );

  const changeMenu = (vl: { keyPath: string[]; key: string }) => {
    menuStore.CHANGE_SELECTED(vl.keyPath);
    router.push(vl.key).finally(() => emit('close'));
  };
</script>

<style scoped>
  .workspace-menu.ant-menu {
    background: transparent;
    border-inline-end: 0;
    font-size: 13px;
  }
  .workspace-menu :deep(.ant-menu-item),
  .workspace-menu :deep(.ant-menu-submenu-title) {
    min-height: 42px;
    line-height: 42px;
    margin: 4px;
    width: calc(100% - 8px);
    border-radius: 7px;
  }
  .workspace-menu :deep(.ant-menu-item-selected) {
    font-weight: 600;
  }
  .workspace-menu :deep(.ant-menu-item::after) {
    display: none;
  }
  .workspace-menu :deep(.ant-menu-sub) {
    background: transparent;
  }
  .workspace-menu :deep(.ant-menu-sub .ant-menu-item) {
    height: 38px;
    min-height: 38px;
    line-height: 38px;
  }
  .workspace-menu :deep(.anticon) {
    font-size: 17px;
  }
  @media (max-width: 991px) {
    .workspace-menu :deep(.ant-menu-item),
    .workspace-menu :deep(.ant-menu-submenu-title) {
      min-height: 44px;
      line-height: 44px;
    }
  }
</style>
