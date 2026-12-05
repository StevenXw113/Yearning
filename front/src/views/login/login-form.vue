<template>
  <a-alert
    v-if="loginError"
    type="error"
    show-icon
    :message="loginError"
    role="alert"
    style="margin-bottom: 20px"
  />
  <a-form
    v-if="mfaRequired"
    layout="vertical"
    :model="mfaForm"
    @finish="mfaConfirm"
  >
    <a-alert
      type="info"
      show-icon
      :message="$t('user.mfa.login.tips')"
      :description="mfaForm.user"
      class="login-mfa-hint"
    />
    <a-form-item
      :label="$t('user.mfa.code')"
      name="code"
      :rules="[
        {
          required: true,
          pattern: /^[0-9]{6}$/,
          message: $t('common.login.codeRequired'),
        },
      ]"
    >
      <a-input
        v-model:value="mfaForm.code"
        class="login-code"
        size="large"
        :placeholder="$t('user.mfa.code')"
        :maxlength="6"
        inputmode="numeric"
        autocomplete="one-time-code"
      />
    </a-form-item>
    <a-button
      type="primary"
      html-type="submit"
      block
      size="large"
      :loading="submitting"
      >{{ $t('common.signin') }}</a-button
    >
    <a-button
      type="text"
      block
      class="login-back"
      :disabled="submitting"
      @click="backToLogin"
      >{{ $t('user.mfa.back') }}</a-button
    >
  </a-form>
  <a-form v-else layout="vertical" :model="loginForm" @finish="userSignIn">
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
        :placeholder="$t('common.login.usernameRequired')"
        autocomplete="username"
        autocapitalize="none"
        :spellcheck="false"
        ><template #prefix><UserOutlined class="login-field-icon" /></template
      ></a-input>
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
        :placeholder="$t('common.login.passwordRequired')"
        autocomplete="current-password"
        ><template #prefix><LockOutlined class="login-field-icon" /></template
      ></a-input-password>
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
    <template v-if="oidcEnabled"
      ><a-divider plain>{{ $t('common.login.or') }}</a-divider
      ><a-button block size="large" :disabled="submitting" @click="oidcSignIn"
        >OIDC {{ $t('common.signin') }}</a-button
      ></template
    >
  </a-form>
</template>
<script setup lang="ts">
  import { UnwrapRef, reactive, ref, onMounted, computed } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { signIn, mfaSignIn, LoginFrom, getOIDCState } from '@/apis/loginApi';
  import router from '@/router';
  import { useUserStore, useMenuStore } from '@/store';
  import { useRoute } from 'vue-router';
  import {
    UserOutlined,
    LockOutlined,
    ArrowRightOutlined,
  } from '@ant-design/icons-vue';

  const { t } = useI18n();
  const loginError = ref('');
  const submitting = ref(false);

  const loginForm: UnwrapRef<LoginFrom> = reactive({
    username: '',
    password: '',
    is_oidc: false,
  });

  // MFA 第二步状态：第一步成功但 payload.mfa_required 时切换视图
  const mfaRequired = ref(false);
  const mfaForm = reactive({ ticket: '', code: '', user: '' });

  const userStore = useUserStore();
  const menuStore = useMenuStore();
  const route = useRoute();

  const oidcEnabled = ref(false);
  const oidcSignInUrl = ref('');

  const query = computed(() => route.query).value;

  const fetchOIDC = async () => {
    const { data } = await getOIDCState();
    if (data.code == 1200 && data.payload.enabled && data.payload.authUrl) {
      oidcEnabled.value = true;
      oidcSignInUrl.value = data.payload.authUrl;
    }
  };

  onMounted(() => {
    fetchOIDC();
    if (query.oidcLogin) {
      // OIDC 回调把登录态放在查询参数里（token/user/real_name/is_record）。
      // 显式构造 LoginRespPayload：route.query 的值是 string|string[]，
      // 直接透传曾让 is_record 以字符串入 store，导致 is_record === 1 判断失效。
      userStore.USER_STORE({
        token: String(query.token ?? ''),
        user: String(query.user ?? ''),
        real_name: String(query.real_name ?? ''),
        is_record: Number(query.is_record ?? 2),
        rule: String(query.rule ?? ''),
      });
      menuStore.CHANGE_SELECTED(['/home']);
      router.replace('/home');
    }
  });

  const oidcSignIn = () => {
    window.location.href = oidcSignInUrl.value;
  };

  const userSignIn = async () => {
    if (submitting.value) return;
    submitting.value = true;
    loginError.value = '';
    try {
      const { data } = await signIn(loginForm);
      if (data.code !== 1200) {
        loginError.value = data.text;
        return;
      }
      if (data.payload?.mfa_required) {
        mfaForm.ticket = data.payload.ticket;
        mfaForm.user = data.payload.user || loginForm.username;
        mfaForm.code = '';
        loginForm.password = '';
        mfaRequired.value = true;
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

  const mfaConfirm = async () => {
    if (submitting.value) return;
    submitting.value = true;
    loginError.value = '';
    try {
      const { data } = await mfaSignIn(mfaForm.ticket, mfaForm.code.trim());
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

  const backToLogin = () => {
    loginError.value = '';
    mfaRequired.value = false;
    mfaForm.ticket = '';
    mfaForm.code = '';
  };
</script>

<style scoped>
  .login-field-icon {
    color: var(--ui-text-muted);
    margin-right: 6px;
  }
  .login-submit.ant-btn {
    margin-top: 8px;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 12px;
  }
  :deep(.ant-input-affix-wrapper),
  :deep(.ant-btn-lg),
  .login-code {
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
  .login-code {
    text-align: center;
    letter-spacing: 6px;
    font-variant-numeric: tabular-nums;
  }
  .login-mfa-hint {
    margin-bottom: 24px;
  }
  .login-back {
    margin-top: 12px;
  }
</style>
