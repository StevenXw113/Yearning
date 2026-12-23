<template>
  <a-alert
    v-if="loginError"
    type="error"
    show-icon
    :message="loginError"
    role="alert"
    style="margin-bottom: 20px"
  />
  <a-form layout="vertical" :model="loginForm" @finish="submitLogin">
    <a-form-item
      :label="$t('user.username')"
      name="username"
      :rules="[
        {
          required: true,
          whitespace: true,
          message: $t('common.login.usernameRequired'),
        },
      ]"
    >
      <a-input
        v-model:value="loginForm.username"
        size="large"
        autocomplete="username"
        autocapitalize="none"
        :spellcheck="false"
      />
    </a-form-item>
    <a-form-item
      :label="$t('user.password')"
      name="password"
      :rules="[
        { required: true, message: $t('common.login.passwordRequired') },
      ]"
    >
      <a-input-password
        v-model:value="loginForm.password"
        size="large"
        autocomplete="current-password"
      />
    </a-form-item>
    <a-button
      type="primary"
      html-type="submit"
      block
      size="large"
      :loading="submitting"
      class="login-submit"
      >{{ $t('common.signin') }}<ArrowRightOutlined
    /></a-button>
    <template v-if="oidc || sso">
      <a-divider plain>{{ $t('common.login.or') }}</a-divider>
      <a-space direction="vertical" style="width: 100%">
        <a-button
          v-if="sso"
          block
          size="large"
          :loading="ssoSubmitting === 'sso'"
          :disabled="submitting"
          @click="enterpriseSignIn('sso')"
        >
          {{ sso.displayName || $t('common.login.sso') }}
        </a-button>
        <a-button
          v-if="oidc"
          block
          size="large"
          :loading="ssoSubmitting === 'oidc'"
          :disabled="submitting"
          @click="enterpriseSignIn('oidc')"
        >
          {{
            oidc.displayName ||
            (sso ? $t('common.login.oidc') : $t('common.login.sso'))
          }}
        </a-button>
      </a-space>
    </template>
  </a-form>
</template>
<script setup lang="ts">
  import { reactive, ref, onMounted, onUnmounted } from 'vue';
  import { useI18n } from 'vue-i18n';
  import {
    signIn,
    type LoginForm,
    type LoginProvider,
    getLoginState,
    getLoginSession,
  } from '@/apis/loginApi';
  import router from '@/router';
  import { useUserStore, useMenuStore } from '@/store';
  import { useRoute } from 'vue-router';
  import { ArrowRightOutlined } from '@ant-design/icons-vue';

  const { t } = useI18n();
  const loginError = ref('');
  const submitting = ref(false);

  const loginForm = reactive<LoginForm>({
    username: '',
    password: '',
  });

  const userStore = useUserStore();
  const menuStore = useMenuStore();
  const route = useRoute();

  const ssoSubmitting = ref<LoginProvider | ''>('');
  const sso = ref<{ displayName?: string }>();
  const oidc = ref<{ displayName?: string; authUrl: string }>();

  const fetchProvider = async (provider: LoginProvider) => {
    try {
      const { data } = await getLoginState(provider);
      if (data.code !== 1200 || !data.payload.enabled) return;
      if (provider === 'sso') {
        sso.value = data.payload;
      } else if (data.payload.authUrl) {
        oidc.value = data.payload;
      }
    } catch {
      loginError.value = t('common.login.ssoUnavailable');
    }
  };

  const restoreLogin = (event: PageTransitionEvent) => {
    if (event.persisted) {
      submitting.value = false;
      ssoSubmitting.value = '';
    }
  };

  onUnmounted(() => window.removeEventListener('pageshow', restoreLogin));

  onMounted(async () => {
    window.addEventListener('pageshow', restoreLogin);
    const query = route.query;
    fetchProvider('oidc');
    fetchProvider('sso');
    if (query.oidcError || query.ssoError) {
      const reason = String(query.oidcError || query.ssoError);
      const messages: Record<string, string> = {
        expired: 'common.login.ssoExpired',
        denied: 'common.login.ssoDenied',
        unavailable: 'common.login.ssoUnavailable',
      };
      loginError.value = t(messages[reason] || 'common.login.ssoFailed');
      await router.replace({ path: '/login' });
      return;
    }
    if (query.oidcLogin || query.ssoLogin) {
      submitting.value = true;
      const provider = query.ssoLogin ? 'sso' : 'oidc';
      ssoSubmitting.value = provider;
      try {
        await router.replace({ path: '/login' });
        const { data } = await getLoginSession(provider);
        if (data.code !== 1200 || !data.payload?.token) {
          loginError.value = t('common.login.ssoExpired');
          return;
        }
        const { returnTo, ...account } = data.payload;
        const target =
          typeof returnTo === 'string' &&
          /^\/(?![/\\])/.test(returnTo) &&
          router.resolve(returnTo).matched.length
            ? returnTo
            : '/home';
        userStore.USER_STORE(account);
        menuStore.CHANGE_SELECTED([router.resolve(target).path]);
        await router.replace(target);
      } catch {
        loginError.value = t('common.login.ssoFailed');
      } finally {
        submitting.value = false;
        ssoSubmitting.value = '';
      }
    }
  });

  const enterpriseSignIn = (provider: LoginProvider) => {
    if (submitting.value) return;
    const returnTo =
      typeof route.query.returnTo === 'string' ? route.query.returnTo : '/home';
    const url =
      provider === 'sso'
        ? `/sso/login?returnTo=${encodeURIComponent(returnTo)}`
        : oidc.value?.authUrl;
    if (!url) return;
    ssoSubmitting.value = provider;
    submitting.value = true;
    window.location.href = url;
  };

  const submitLogin = async () => {
    if (submitting.value) return;
    submitting.value = true;
    loginError.value = '';
    try {
      const { data } = await signIn(loginForm);
      if (data.code !== 1200) {
        loginError.value = data.text;
        return;
      }
      userStore.USER_STORE(data.payload);
      menuStore.CHANGE_SELECTED(['/home']);
      router.replace('/home');
    } catch {
      loginError.value = t('common.login.networkError');
    } finally {
      submitting.value = false;
    }
  };
</script>

<style scoped>
  .login-submit.ant-btn {
    margin-top: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 12px;
  }
  :deep(.ant-input-affix-wrapper),
  :deep(.ant-btn-lg) {
    min-height: 46px;
    font-size: 14px;
  }
  :deep(.ant-form-item) {
    margin-bottom: 22px;
  }
  :deep(.ant-form-item-label > label) {
    font-size: 13px;
    font-weight: 500;
  }
</style>
