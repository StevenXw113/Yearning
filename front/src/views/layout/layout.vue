<template>
  <div v-watermark="{ text: userStore.account.user }" class="app-shell">
    <a-layout class="app-layout">
      <a-layout-sider
        v-if="!isMobile"
        class="app-sidebar"
        :collapsed="collapsed"
        :collapsed-width="76"
        :width="232"
        :trigger="null"
        collapsible
      >
        <RouterLink
          class="app-brand"
          to="/home/workplace"
          :aria-label="t('menu.home')"
        >
          <img :src="logoUrl" alt="" /><span v-if="!collapsed"
            >Yearning<small>{{ t('common.workspace.subtitle') }}</small></span
          >
        </RouterLink>
        <nav :aria-label="t('common.navigation')"
          ><Menu :collapsed="collapsed"
        /></nav>
        <div v-if="!collapsed" class="sidebar-footer"
          ><span class="sidebar-footer-mark">Y</span
          ><div
            >{{ t('common.workspace.title') }}<small>{{ Version }}</small></div
          ></div
        >
      </a-layout-sider>
      <a-drawer
        v-model:open="mobileOpen"
        placement="left"
        :width="272"
        :title="'Yearning'"
        :body-style="{ padding: '12px 8px' }"
      >
        <nav :aria-label="t('common.navigation')"
          ><Menu @close="mobileOpen = false"
        /></nav>
      </a-drawer>
      <a-layout class="app-main">
        <a-layout-header class="app-header">
          <div class="header-location">
            <a-button
              type="text"
              class="header-icon"
              :aria-label="t('common.navigation.toggle')"
              :aria-expanded="isMobile ? mobileOpen : !collapsed"
              @click="toggleNavigation"
            >
              <template #icon
                ><MenuUnfoldOutlined
                  v-if="isMobile || collapsed" /><MenuFoldOutlined v-else
              /></template>
            </a-button>
            <div class="header-breadcrumb"
              ><span>{{ sectionTitle }}</span
              ><span class="breadcrumb-divider">/</span
              ><strong>{{ pageTitle }}</strong></div
            >
          </div>
          <div class="header-actions">
            <a-tooltip :title="t('common.fullscreen')"
              ><a-button
                type="text"
                class="header-icon fullscreen-action"
                :aria-label="t('common.fullscreen')"
                @click="toggle"
                ><template #icon
                  ><FullscreenExitOutlined
                    v-if="isFullscreen" /><FullscreenOutlined
                    v-else /></template></a-button
            ></a-tooltip>
            <a-tooltip
              :title="isDark ? t('common.theme.light') : t('common.theme.dark')"
            >
              <a-button
                type="text"
                class="header-icon"
                :aria-label="
                  isDark ? t('common.theme.light') : t('common.theme.dark')
                "
                @click="toggleTheme"
              >
                <template #icon
                  ><svg
                    class="theme-icon"
                    viewBox="0 0 24 24"
                    aria-hidden="true"
                  >
                    <template v-if="isDark">
                      <circle cx="12" cy="12" r="4" />
                      <path
                        d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5L19 19M5 19l1.5-1.5M17.5 6.5L19 5"
                      />
                    </template>
                    <path
                      v-else
                      d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"
                    /></svg
                ></template>
              </a-button>
            </a-tooltip>
            <span class="header-divider" aria-hidden="true" />
            <a-dropdown :trigger="['click']">
              <button class="user-entry" type="button" aria-haspopup="menu"
                ><span class="user-avatar">{{
                  userStore.account.user?.slice(0, 1).toUpperCase()
                }}</span
                ><span class="user-name">{{
                  userStore.account.real_name || userStore.account.user
                }}</span
                ><DownOutlined class="user-chevron"
              /></button>
              <template #overlay
                ><a-menu @click="changeUser"
                  ><a-menu-item key="/home/profile"
                    ><UserOutlined />
                    {{ t('common.profile.title') }}</a-menu-item
                  ><a-menu-divider /><a-menu-item key="/exist"
                    ><LogoutOutlined /> {{ t('menu.loginout') }}</a-menu-item
                  ></a-menu
                ></template
              >
            </a-dropdown>
          </div>
        </a-layout-header>
        <a-layout-content id="main-content" class="app-content"
          ><router-view
        /></a-layout-content>
      </a-layout>
    </a-layout>
  </div>
</template>

<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import { RouterLink, useRouter, useRoute } from 'vue-router';
  import { useI18n } from 'vue-i18n';
  import { useFullscreen, useMediaQuery } from '@vueuse/core';
  import {
    FullscreenOutlined,
    FullscreenExitOutlined,
    MenuUnfoldOutlined,
    MenuFoldOutlined,
    DownOutlined,
    UserOutlined,
    LogoutOutlined,
  } from '@ant-design/icons-vue';
  import { toggleTheme, isDark as currentTheme } from '@/style/theme';
  import { Version } from '@/config/vars';
  import Menu from '@/components/menu/menu.vue';
  import { useUserStore } from '@/store';

  const { t } = useI18n();
  const router = useRouter();
  const route = useRoute();
  const userStore = useUserStore();
  const collapsed = ref(false);
  const mobileOpen = ref(false);
  const isMobile = useMediaQuery('(max-width: 991px)');
  const isDark = computed(() => currentTheme.value === 'dark');
  const logoUrl = import.meta.env.BASE_URL + 'icon.png';
  const { isFullscreen, toggle } = useFullscreen();
  const toggleNavigation = () =>
    isMobile.value
      ? (mobileOpen.value = !mobileOpen.value)
      : (collapsed.value = !collapsed.value);
  watch(isMobile, () => {
    mobileOpen.value = false;
  });
  const pageTitle = computed(() => {
    const key: Record<string, string> = {
      '/home/workplace': 'menu.home',
      '/home/profile': 'common.profile.title',
      '/advisor/ai': 'menu.order.advisor',
      '/apply/list': 'menu.order.apply',
      '/apply/order': 'order.apply.commit.title',
      '/apply/batch': 'common.batchOrder',
      '/apply/query': 'menu.order.query',
      '/server/order/common/list': 'menu.order.self',
      '/server/order/audit/list': 'menu.order.title',
      '/server/order/audit': 'menu.order.title',
      '/server/query/list': 'menu.order.query',
      '/manager/db': 'menu.manage.source',
      '/manager/user': 'menu.manage.user',
      '/manager/flow': 'menu.manage.flow',
      '/manager/policy': 'menu.manage.policy',
      '/manager/rules': 'menu.manage.rule',
      '/manager/autotask': 'menu.manage.auto',
      '/manager/board': 'menu.manage.board',
      '/manager/setting': 'menu.manage.setting',
    };
    return key[route.path]
      ? t(key[route.path])
      : String(route.meta.title || t('common.workspace.title'));
  });
  const sectionTitle = computed(() =>
    route.path.startsWith('/manager')
      ? t('menu.manage')
      : route.path.startsWith('/server')
        ? t('menu.order.title')
        : t('common.workspace.title'),
  );
  const changeUser = (event: { key: string | number }) => {
    if (event.key === '/exist') {
      sessionStorage.clear();
      userStore.account.token = '';
      router.push('/login');
    } else router.push(String(event.key));
  };
</script>

<style scoped>
  .app-layout {
    min-height: 100dvh;
  }
  .app-sidebar {
    position: sticky;
    top: 0;
    height: 100dvh;
    background: var(--ui-surface);
    border-right: 1px solid var(--ui-border);
  }
  .app-sidebar :deep(.ant-layout-sider-children) {
    display: flex;
    flex-direction: column;
  }
  .app-brand {
    display: flex;
    align-items: center;
    gap: 11px;
    height: 80px;
    flex-shrink: 0;
    padding: 0 22px;
    color: var(--ui-text);
    font-size: 21px;
    font-weight: 700;
    letter-spacing: -0.6px;
    white-space: nowrap;
  }
  .app-brand img {
    width: 32px;
    height: 32px;
    flex-shrink: 0;
  }
  .app-brand small {
    display: block;
    margin-top: 1px;
    color: var(--ui-text-muted);
    font-size: 11px;
    font-weight: 400;
    letter-spacing: 1px;
  }
  .app-sidebar nav {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 8px 8px 24px;
  }
  .sidebar-footer {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 12px 20px 20px;
    padding-top: 18px;
    border-top: 1px solid var(--ui-border);
    font-size: 12px;
    color: var(--ui-text-muted);
  }
  .sidebar-footer small {
    display: block;
    margin-top: 3px;
    font-size: 11px;
  }
  .sidebar-footer-mark {
    display: grid;
    place-items: center;
    width: 30px;
    height: 30px;
    background: var(--ui-surface-2);
    border: 1px solid var(--ui-border);
    border-radius: 8px;
    font-weight: 700;
  }
  .app-main {
    min-width: 0;
  }
  .app-header {
    position: sticky;
    top: 0;
    z-index: 20;
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    height: 64px;
    padding: 0 28px;
    background: var(--ui-surface);
    border-bottom: 1px solid var(--ui-border);
    line-height: normal;
  }
  .header-location,
  .header-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .header-location {
    flex: 1;
  }
  .header-icon.ant-btn {
    display: inline-grid;
    place-items: center;
    width: 40px;
    height: 40px;
    flex-shrink: 0;
    color: var(--ui-text-muted);
  }
  .header-breadcrumb {
    display: flex;
    gap: 12px;
    align-items: center;
    min-width: 0;
    font-size: 13px;
    color: var(--ui-text-muted);
  }
  .header-breadcrumb strong {
    color: var(--ui-text);
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .breadcrumb-divider {
    color: var(--ui-border);
  }
  .header-divider {
    width: 1px;
    height: 24px;
    margin: 0 8px;
    background: var(--ui-border);
  }
  .user-entry {
    display: flex;
    align-items: center;
    gap: 9px;
    min-height: 40px;
    padding: 4px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--ui-text);
    font: inherit;
  }
  .user-entry:hover {
    background: var(--ui-surface-2);
  }
  .user-avatar {
    display: grid;
    place-items: center;
    width: 30px;
    height: 30px;
    color: var(--ui-focus);
    background: var(--ui-accent-soft);
    border-radius: 50%;
    font-size: 12px;
    font-weight: 600;
  }
  .user-name {
    max-width: 140px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13px;
  }
  .user-chevron {
    color: var(--ui-text-muted);
    font-size: 10px;
  }
  .theme-icon {
    width: 18px;
    height: 18px;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.7;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .app-content {
    min-width: 0;
    margin: 0;
    padding: 28px 32px 40px;
  }
  @media (max-width: 1200px) {
    .app-content {
      padding: 24px;
    }
  }
  @media (max-width: 767px) {
    .app-header {
      padding: 0 12px;
      height: 60px;
    }
    .app-content {
      padding: 20px 16px 32px;
    }
    .header-breadcrumb > span,
    .user-name,
    .user-chevron,
    .header-icon.fullscreen-action {
      display: none;
    }
    .header-divider {
      margin: 0 2px;
    }
    .header-actions {
      gap: 2px;
    }
    .header-icon.ant-btn {
      width: 44px;
      height: 44px;
    }
  }
</style>
