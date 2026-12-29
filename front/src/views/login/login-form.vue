<template>
  <div class="sso-login">
    <a-alert v-if="loginError" type="error" :message="loginError" show-icon />
    <form v-if="local" class="sso-login" @submit.prevent="localSignIn">
      <div class="field">
        <label for="local-user">管理员账号</label>
        <a-input
          id="local-user"
          v-model:value="username"
          size="large"
          autocomplete="username"
          :disabled="submitting"
        />
      </div>
      <div class="field">
        <label for="local-password">密码</label>
        <a-input-password
          id="local-password"
          v-model:value="password"
          size="large"
          autocomplete="current-password"
          :disabled="submitting"
        />
      </div>
      <a-button
        html-type="submit"
        type="primary"
        size="large"
        block
        :disabled="!username.trim() || !password"
        :loading="submitting"
      >
        {{ t('common.signin') }}
      </a-button>
    </form>
    <a-button
      v-else-if="provider || loading"
      type="primary"
      size="large"
      block
      :loading="submitting || loading"
      @click="signIn()"
    >
      {{ provider?.displayName || '企业统一登录' }}
    </a-button>
    <a-button v-else block @click="loadProvider">重新检查登录服务</a-button>
    <a-button
      v-if="provider && localAdminEnabled"
      type="link"
      :disabled="submitting"
      @click="switchMethod"
      >{{ local ? '返回企业统一登录' : '本地管理员登录' }}</a-button
    >
  </div>
</template>
<script setup lang="ts">
  import { ref, onMounted, onUnmounted } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { LoginRespPayload } from '@/types';
  import {
    getLoginState,
    getLoginSession,
    localAdminLogin,
  } from '@/apis/loginApi';
  import router from '@/router';
  import { useUserStore, useMenuStore } from '@/store';
  import { useRoute } from 'vue-router';
  const { t } = useI18n(),
    route = useRoute(),
    userStore = useUserStore(),
    menuStore = useMenuStore();
  const loginError = ref(''),
    submitting = ref(false),
    loading = ref(true),
    localAdminEnabled = ref(false),
    local = ref(false),
    username = ref('local_admin'),
    password = ref(''),
    provider = ref<{ displayName?: string; autoLogin?: boolean }>();
  async function loadProvider() {
    loading.value = true;
    loginError.value = '';
    try {
      const { data } = await getLoginState();
      const state = data.code === 1200 ? data.payload : undefined;
      provider.value = state?.enabled ? state : undefined;
      localAdminEnabled.value = state?.localAdminEnabled === true;
      local.value = localAdminEnabled.value && !provider.value;
      if (!provider.value && !local.value)
        loginError.value = '企业统一登录尚未启用，请联系平台管理员。';
    } catch {
      loginError.value = t('common.login.ssoUnavailable');
    } finally {
      loading.value = false;
    }
  }
  function switchMethod() {
    local.value = !local.value;
    password.value = '';
    loginError.value = '';
  }
  async function finish(payload: LoginRespPayload & { returnTo?: string }) {
    const { returnTo, ...account } = payload;
    const target =
      typeof returnTo === 'string' &&
      /^\/(?![/\\])/.test(returnTo) &&
      router.resolve(returnTo).matched.length
        ? returnTo
        : '/home';
    userStore.USER_STORE(account);
    menuStore.CHANGE_SELECTED([router.resolve(target).path]);
    await router.replace(target);
  }
  async function localSignIn() {
    if (
      !local.value ||
      submitting.value ||
      !username.value.trim() ||
      !password.value
    )
      return;
    submitting.value = true;
    loginError.value = '';
    try {
      const { data } = await localAdminLogin(
        username.value.trim(),
        password.value,
      );
      if (data.code !== 1200 || !data.payload?.token) throw new Error();
      await finish({ ...data.payload, returnTo: route.query.returnTo });
    } catch (error) {
      loginError.value =
        (error as { response?: { status: number } })?.response?.status === 429
          ? '尝试次数过多，请一分钟后重试。'
          : '登录失败，请检查管理员账号和密码。';
    } finally {
      password.value = '';
      submitting.value = false;
    }
  }
  function signIn(automatic = false) {
    if (!provider.value || submitting.value) return;
    submitting.value = true;
    const target =
      typeof route.query.returnTo === 'string' ? route.query.returnTo : '/home';
    const url = `/sso/login?returnTo=${encodeURIComponent(target)}`;
    if (automatic) window.location.replace(url);
    else window.location.assign(url);
  }
  function restore(e: PageTransitionEvent) {
    if (e.persisted) submitting.value = false;
  }
  onUnmounted(() => window.removeEventListener('pageshow', restore));
  onMounted(async () => {
    window.addEventListener('pageshow', restore);
    const query = route.query;
    await loadProvider();
    if (!provider.value || route.query !== query) return;
    if ('ssoError' in query) {
      const reason = String(query.ssoError);
      const messages: Record<string, string> = {
        expired: 'common.login.ssoExpired',
        denied: 'common.login.ssoDenied',
        unavailable: 'common.login.ssoUnavailable',
      };
      loginError.value = t(messages[reason] || 'common.login.ssoFailed');
      await router.replace({ path: '/login' });
      return;
    }
    if ('ssoLogin' in query) {
      submitting.value = true;

      try {
        await router.replace({ path: '/login' });
        const { data } = await getLoginSession();
        if (data.code !== 1200 || !data.payload?.token) {
          loginError.value = t('common.login.ssoExpired');
          return;
        }
        await finish(data.payload);
      } catch {
        loginError.value = t('common.login.ssoFailed');
      } finally {
        submitting.value = false;
      }
    } else if (
      provider.value.autoLogin === true &&
      query.auto_sign_in === 'true'
    ) {
      signIn(true);
    }
  });
</script>
<style scoped>
  .sso-login {
    display: grid;
    gap: 20px;
  }
  .field {
    display: grid;
    gap: 8px;
    color: var(--ui-text);
  }
  .field label {
    font-weight: 500;
    line-height: 20px;
  }
  .sso-login :deep(.ant-btn-primary) {
    min-height: 44px;
    font-weight: 500;
  }
  form.sso-login :deep(.ant-btn-primary) {
    margin-top: 4px;
  }
</style>
