<template>
  <div class="sidebar-actions" :class="{ 'is-collapsed': collapsed }">
    <a-dropdown :trigger="['click']" placement="topLeft">
      <button
        class="user-entry"
        type="button"
        aria-haspopup="menu"
        :aria-label="userStore.account.real_name || userStore.account.user"
        ><span class="user-avatar">{{
          userStore.account.user?.slice(0, 1).toUpperCase()
        }}</span
        ><span v-if="!collapsed" class="user-name">{{
          userStore.account.real_name || userStore.account.user
        }}</span
        ><UpOutlined v-if="!collapsed" class="user-chevron"
      /></button>
      <template #overlay
        ><a-menu @click="changeUser"
          ><a-menu-item key="/home/profile"
            ><UserOutlined /> {{ t('common.profile.title') }}</a-menu-item
          ><a-menu-divider /><a-menu-item key="/exist"
            ><LogoutOutlined /> {{ t('menu.loginout') }}</a-menu-item
          ></a-menu
        ></template
      >
    </a-dropdown>

    <div class="sidebar-tools">
      <a-tooltip :title="t('common.fullscreen')"
        ><a-button
          type="text"
          class="action-icon fullscreen-action"
          :aria-label="t('common.fullscreen')"
          @click="toggle"
          ><template #icon
            ><FullscreenExitOutlined v-if="isFullscreen" /><FullscreenOutlined
              v-else /></template></a-button
      ></a-tooltip>
      <a-tooltip
        :title="isDark ? t('common.theme.light') : t('common.theme.dark')"
      >
        <a-button
          type="text"
          class="action-icon"
          :aria-label="
            isDark ? t('common.theme.light') : t('common.theme.dark')
          "
          @click="toggleTheme"
        >
          <template #icon
            ><svg class="theme-icon" viewBox="0 0 24 24" aria-hidden="true">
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

      <slot name="navigation" />
      <span v-if="!collapsed" class="sidebar-version">{{ Version }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { computed } from 'vue';
  import { ssoLogout, localAdminLogout } from '@/apis/loginApi';
  import { antdFeedback } from '@/config/antdApp';
  import { useRouter } from 'vue-router';
  import { useI18n } from 'vue-i18n';
  import { useFullscreen } from '@vueuse/core';
  import {
    FullscreenOutlined,
    FullscreenExitOutlined,
    UpOutlined,
    UserOutlined,
    LogoutOutlined,
  } from '@ant-design/icons-vue';
  import { toggleTheme, isDark as currentTheme } from '@/style/theme';
  import { Version } from '@/config/vars';
  import { useUserStore } from '@/store';

  withDefaults(defineProps<{ collapsed?: boolean }>(), { collapsed: false });
  const emit = defineEmits<{ navigate: [] }>();
  const { t } = useI18n();
  const router = useRouter();
  const userStore = useUserStore();
  const isDark = computed(() => currentTheme.value === 'dark');
  const { isFullscreen, toggle } = useFullscreen();
  const changeUser = async (event: { key: string | number }) => {
    if (event.key === '/exist') {
      const local = userStore.account.token.startsWith('local.');
      let redirect = false;
      if (local || userStore.account.token.startsWith('sso.')) {
        try {
          if (local) await localAdminLogout();
          else {
            const { data } = await ssoLogout();
            redirect = data?.payload?.navigate === '/sso/end-session';
          }
        } catch {
          antdFeedback.notification.warning({
            message: local
              ? '未能确认本地会话已撤销，请重新登录以替换旧会话。'
              : t('common.login.ssoLogoutFailed'),
          });
        }
      }
      userStore.clearSession();
      if (redirect) window.location.assign('/sso/end-session');
      else router.push('/login');
    } else router.push(String(event.key));
    emit('navigate');
  };
</script>

<style scoped>
  .sidebar-actions {
    flex-shrink: 0;
    margin: 0 12px;
    padding: 12px 0;
    border-top: 1px solid var(--ui-border);
  }
  .sidebar-tools {
    display: flex;
    align-items: center;
    gap: 4px;
    margin-top: 8px;
  }
  .action-icon.ant-btn {
    display: inline-grid;
    place-items: center;
    width: 40px;
    height: 40px;
    flex-shrink: 0;
    color: var(--ui-text-muted);
  }
  .sidebar-version {
    margin-left: auto;
    padding-right: 8px;
    color: var(--ui-text-muted);
    font-size: 12px;
    white-space: nowrap;
  }
  .user-entry {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 44px;
    padding: 6px 8px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--ui-text);
    font: inherit;
    cursor: pointer;
  }
  .user-entry:hover {
    background: var(--ui-surface-2);
  }
  .user-entry:focus-visible {
    outline: 2px solid var(--ui-focus);
    outline-offset: 2px;
  }
  .user-avatar {
    display: grid;
    place-items: center;
    flex-shrink: 0;
    width: 30px;
    height: 30px;
    color: var(--ui-focus);
    background: var(--ui-accent-soft);
    border-radius: 50%;
    font-size: 12px;
    font-weight: 600;
  }
  .user-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13px;
  }
  .user-chevron {
    margin-left: auto;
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
  .is-collapsed .user-entry {
    justify-content: center;
  }
  .is-collapsed .sidebar-tools {
    flex-direction: column;
  }
</style>
