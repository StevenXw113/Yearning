<template>
  <div v-watermark="{ text: userStore.account.user }" class="app-shell">
    <a
      class="skip-content"
      href="#main-content"
      @click.prevent="focusContent"
      >{{ t('common.skip') }}</a
    >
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
        <div class="sidebar-heading" :class="{ 'is-collapsed': collapsed }">
          <RouterLink
            class="app-brand"
            to="/home/workplace"
            :aria-label="t('menu.home')"
          >
            <img :src="branding.logo || defaultBrandIcon" alt="" /><span
              v-if="!collapsed"
              :title="branding.product_name"
              >{{ branding.product_name }}</span
            >
          </RouterLink>
        </div>
        <nav id="sidebar-navigation" :aria-label="t('common.navigation')"
          ><Menu :collapsed="collapsed"
        /></nav>
        <NavigationActions :collapsed="collapsed">
          <template #navigation>
            <a-button
              type="text"
              class="navigation-toggle"
              :aria-label="t('common.navigation.toggle')"
              :title="t('common.navigation.toggle')"
              :aria-expanded="!collapsed"
              aria-controls="sidebar-navigation"
              @click="toggleNavigation"
            >
              <template #icon
                ><MenuUnfoldOutlined v-if="collapsed" /><MenuFoldOutlined
                  v-else
              /></template>
            </a-button>
          </template>
        </NavigationActions>
      </a-layout-sider>
      <a-drawer
        v-model:open="mobileOpen"
        placement="left"
        :width="272"
        :title="branding.product_name"
        :body-style="{
          padding: '12px 8px 0',
          display: 'flex',
          flexDirection: 'column',
        }"
      >
        <nav class="mobile-navigation" :aria-label="t('common.navigation')"
          ><Menu @close="mobileOpen = false"
        /></nav>
        <NavigationActions @navigate="mobileOpen = false" />
      </a-drawer>
      <a-layout class="app-main">
        <a-layout-header v-if="isMobile" class="app-header">
          <a-button
            type="text"
            class="navigation-toggle"
            :aria-label="t('common.navigation.toggle')"
            :aria-expanded="mobileOpen"
            @click="toggleNavigation"
          >
            <template #icon><MenuUnfoldOutlined /></template>
          </a-button>
          <RouterLink
            class="mobile-brand"
            to="/home/workplace"
            :aria-label="t('menu.home')"
            >{{ branding.product_name }}</RouterLink
          >
        </a-layout-header>
        <a-layout-content id="main-content" tabindex="-1" class="app-content"
          ><router-view
        /></a-layout-content>
      </a-layout>
    </a-layout>
    <AssistantFloating />
  </div>
</template>

<script setup lang="ts">
  import { ref, watch } from 'vue';
  import { RouterLink } from 'vue-router';
  import { useI18n } from 'vue-i18n';
  import { useMediaQuery, useLocalStorage } from '@vueuse/core';
  import { MenuUnfoldOutlined, MenuFoldOutlined } from '@ant-design/icons-vue';
  import Menu from '@/components/menu/menu.vue';
  import NavigationActions from './navigationActions.vue';
  import AssistantFloating from '@/components/assistant/floating.vue';
  import { branding, defaultBrandIcon } from '@/config/branding';
  import { useUserStore } from '@/store';

  const { t } = useI18n();
  const userStore = useUserStore();
  const collapsed = useLocalStorage('yearning.navigation.collapsed', false);
  function focusContent() {
    document.getElementById('main-content')?.focus();
  }
  const mobileOpen = ref(false);
  const isMobile = useMediaQuery('(max-width: 991px)');
  const toggleNavigation = () =>
    isMobile.value
      ? (mobileOpen.value = !mobileOpen.value)
      : (collapsed.value = !collapsed.value);
  watch(isMobile, () => {
    mobileOpen.value = false;
  });
</script>

<style scoped>
  .skip-content {
    position: fixed;
    left: 12px;
    top: 12px;
    z-index: 1100;
    transform: translateY(-160%);
    padding: 8px 16px;
    background: var(--ui-surface);
    color: var(--ui-focus);
    border-radius: 8px;
  }
  .skip-content:focus {
    transform: none;
  }
  .app-content:focus {
    outline: none;
  }
  .mobile-brand {
    margin: 0 56px 0 8px;
    color: var(--ui-text);
    font-size: 17px;
    font-weight: 600;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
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
  .sidebar-heading {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 68px;
    flex-shrink: 0;
    padding: 0 12px 0 20px;
  }
  .sidebar-heading.is-collapsed {
    justify-content: center;
    padding: 0;
  }
  .sidebar-heading.is-collapsed .app-brand {
    flex: 0 0 auto;
  }
  .app-brand {
    display: flex;
    align-items: center;
    gap: 11px;
    flex: 1;
    min-width: 0;
    color: var(--ui-text);
    font-size: 21px;
    font-weight: 700;
    letter-spacing: -0.6px;
    white-space: nowrap;
  }
  .app-brand span {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .app-brand img {
    object-fit: contain;
    width: 32px;
    height: 32px;
    flex-shrink: 0;
  }
  .app-sidebar nav {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 8px 8px 24px;
  }
  .app-main {
    min-width: 0;
  }
  .app-header {
    position: sticky;
    top: 0;
    z-index: 20;
    display: flex;
    align-items: center;
    height: 56px;
    padding: 0 12px;
    background: var(--ui-surface);
    border-bottom: 1px solid var(--ui-border);
    line-height: normal;
  }
  .navigation-toggle.ant-btn {
    display: inline-grid;
    place-items: center;
    width: 40px;
    height: 40px;
    flex-shrink: 0;
    color: var(--ui-text-muted);
  }
  .mobile-navigation {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding-bottom: 16px;
  }
  .app-content {
    min-width: 0;
    margin: 0;
    padding: 24px 28px 80px;
  }
  @media (max-width: 1200px) {
    .app-content {
      padding: 24px;
    }
  }
  @media (max-width: 767px) {
    .app-content {
      padding: 16px 16px max(28px, env(safe-area-inset-bottom));
    }
    .navigation-toggle.ant-btn {
      width: 44px;
      height: 44px;
    }
  }
</style>
