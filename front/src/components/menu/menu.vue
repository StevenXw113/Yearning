<template>
  <div v-if="!collapsed" class="page-finder">
    <a-auto-complete
      v-model:value="term"
      :options="matches"
      :dropdown-match-select-width="260"
      :not-found-content="term.trim() ? t('common.noPage') : null"
      :default-active-first-option="true"
      @select="jump"
      @keydown.esc="term = ''"
    >
      <a-input
        allow-clear
        :placeholder="t('common.findPage')"
        :aria-label="t('common.findPage')"
        ><template #prefix><SearchOutlined aria-hidden="true" /></template
      ></a-input>
    </a-auto-complete>
  </div>
  <a-menu
    v-model:openKeys="openKeys"
    :selected-keys="selectedKey"
    class="workspace-menu"
    mode="inline"
    @click="changeMenu"
  >
    <template v-for="item in items" :key="item.key">
      <a-sub-menu v-if="item.children" :key="item.key" :title="item.title">
        <template #icon><component :is="item.icon" /></template>
        <a-menu-item
          v-for="child in item.children"
          :key="child.key"
          :title="child.title"
          ><component v-if="child.icon" :is="child.icon" /><span>{{
            child.title
          }}</span></a-menu-item
        >
      </a-sub-menu>
      <a-menu-item v-else :key="item.key" :title="item.title"
        ><component :is="item.icon" /><span>{{ item.title }}</span></a-menu-item
      >
    </template>
  </a-menu>
</template>
<script lang="ts" setup>
  import {
    SearchOutlined,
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
  import { computed, ref, watch, type Component } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { useRoute } from 'vue-router';
  import router from '@/router';
  import { getAccess } from '@/apis/access';
  import {
    activeAssistantSession,
    assistantIsAdmin,
    getAssistantSources,
  } from '@/apis/assistant';

  const emit = defineEmits(['close']);

  const userStore = useUserStore();
  const menuStore = useMenuStore();

  const platformAdmin = ref(false);
  const canApprove = ref(false),
    canAudit = ref(false);
  let permissionVersion = 0;
  watch(
    () => userStore.account?.token,
    async (token) => {
      const version = ++permissionVersion;
      assistantIsAdmin.value = false;
      activeAssistantSession.value = '';
      platformAdmin.value = canApprove.value = canAudit.value = false;
      if (!token) return;
      void getAccess()
        .then(({ data }) => {
          if (version !== permissionVersion || data.code !== 1200) return;
          platformAdmin.value = data.payload.admin;
          canApprove.value = data.payload.roles.includes('approver');
          canAudit.value = data.payload.roles.includes('auditor');
        })
        .catch(() => {});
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
  const { t } = useI18n();
  type Entry = {
    key: string;
    title: string;
    icon?: Component;
    children?: Entry[];
  };
  const items = computed(() => {
    const list: Entry[] = [
      { key: '/home', title: t('menu.home'), icon: HomeOutlined },
      {
        key: '/server/order/common/list',
        title: t('menu.order.self'),
        icon: UserOutlined,
      },
      { key: '/apply', title: t('menu.order.apply'), icon: ConsoleSqlOutlined },
    ];
    if (platformAdmin.value)
      list.push({
        key: '/comptroller/order/record',
        title: t('menu.comptroller.title'),
        icon: AreaChartOutlined,
      });
    if (platformAdmin.value || canApprove.value)
      list.push({
        key: 'audit',
        title: t('menu.order.title'),
        icon: AuditOutlined,
        children: [
          { key: '/server/order/audit/list', title: t('menu.order.order') },
          ...(platformAdmin.value
            ? [{ key: '/server/query/list', title: t('menu.order.query') }]
            : []),
        ],
      });
    if (platformAdmin.value)
      list.push({
        key: 'manage',
        title: t('menu.manage'),
        icon: CloudSyncOutlined,
        children: [
          {
            key: '/manager/members',
            title: t('menu.manage.user'),
            icon: UserAddOutlined,
          },
          {
            key: '/manager/db',
            title: t('menu.manage.source'),
            icon: CloudServerOutlined,
          },
          {
            key: '/manager/flow',
            title: t('menu.manage.flow'),
            icon: PartitionOutlined,
          },
          {
            key: '/manager/policy',
            title: t('menu.manage.policy'),
            icon: UsergroupAddOutlined,
          },
          {
            key: '/manager/rules',
            title: t('menu.manage.rule'),
            icon: CrownOutlined,
          },
          {
            key: '/manager/autotask',
            title: t('menu.manage.auto'),
            icon: PaperClipOutlined,
          },
          {
            key: '/manager/board',
            title: t('menu.manage.board'),
            icon: DotChartOutlined,
          },
          {
            key: '/manager/setting',
            title: t('menu.manage.setting'),
            icon: ToolOutlined,
          },
        ],
      });
    else if (canAudit.value)
      list.push({
        key: '/manager/policy',
        title: t('menu.manage.policy'),
        icon: AreaChartOutlined,
      });
    if (assistantIsAdmin.value)
      list.push({
        key: 'assistant-admin',
        title: t('common.aiSettings'),
        icon: ConsoleSqlOutlined,
        children: [
          {
            key: '/admin/review-engine/providers',
            title: 'AI Provider',
            icon: ConsoleSqlOutlined,
          },
          {
            key: '/admin/review-engine/ai-budget',
            title: t('common.aiBudget'),
            icon: DotChartOutlined,
          },
        ],
      });
    return list;
  });
  const term = ref('');
  const destinations = computed(() => [
    ...items.value.flatMap(
      (item) =>
        item.children?.map((child) => ({
          value: child.key,
          label: item.title + ' / ' + child.title,
        })) ?? [{ value: item.key, label: item.title }],
    ),
    { value: '/home/profile', label: t('common.profile.title') },
  ]);
  const matches = computed(() => {
    const q = term.value.trim().toLowerCase();
    return q
      ? destinations.value.filter(
          ({ label, value }) =>
            label.toLowerCase().includes(q) || value.toLowerCase().includes(q),
        )
      : [];
  });
  const jump = (key: string) => {
    if (!destinations.value.some((item) => item.value === key)) return;
    term.value = '';
    const parent = items.value.find((item) =>
      item.children?.some((child) => child.key === key),
    );
    changeMenu({ key, keyPath: parent ? [key, parent.key] : [key] });
  };
  const openKeys = ref<string[]>([]);
  const selectedKey = computed(() => {
    if (route.path.includes('/order/common/'))
      return ['/server/order/common/list'];
    if (route.path.includes('/order/audit/'))
      return ['/server/order/audit/list'];
    if (route.path.startsWith('/home')) return ['/home'];
    if (route.path.startsWith('/apply')) return ['/apply'];
    if (route.path.startsWith('/comptroller'))
      return ['/comptroller/order/record'];
    return [route.path];
  });
  watch(
    [() => route.path, () => props.collapsed],
    () => {
      term.value = '';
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
  .page-finder {
    padding: 0 6px 12px;
  }
  .page-finder :deep(.ant-select) {
    width: 100%;
  }
  .page-finder :deep(input::-webkit-search-cancel-button) {
    appearance: none;
  }
  .page-finder :deep(.ant-input-prefix) {
    color: var(--ui-text-muted);
    margin-inline-end: 8px;
  }
  .workspace-menu.ant-menu {
    background: transparent;
    border-inline-end: 0;
    font-size: 14px;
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
  .workspace-menu :deep(.ant-menu-sub.ant-menu-inline) {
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
