<template>
  <img src="../../assets/login/logo.png" width="350" />
  <br />
  <!-- 第二步：MFA 动态码（第一步密码通过且账号启用了 MFA 时显示） -->
  <a-form v-if="mfaRequired" :model="mfaForm">
    <a-form-item>
      <a-typography-text style="color: rgba(255, 255, 255, 0.75)">
        {{ $t('user.mfa.login.tips') }}（{{ mfaForm.user }}）
      </a-typography-text>
    </a-form-item>
    <a-form-item>
      <a-input
        v-model:value="mfaForm.code"
        class="login-input login-code"
        :placeholder="$t('user.mfa.code')"
        :aria-label="$t('user.mfa.code')"
        :maxlength="6"
        @press-enter="() => mfaConfirm()"
      />
    </a-form-item>
    <a-button type="primary" block @click="mfaConfirm">{{
      $t('common.signin')
    }}</a-button>
    <a-button type="text" block style="margin-top: 10px" @click="backToLogin">
      {{ $t('user.mfa.back') }}
    </a-button>
  </a-form>
  <!-- 第一步：账号密码 -->
  <a-form v-else :model="loginForm">
    <a-form-item>
      <a-input
        v-model:value="loginForm.username"
        class="login-input"
        :placeholder="$t('user.username')"
        :aria-label="$t('user.username')"
      />
    </a-form-item>
    <a-form-item>
      <a-input
        v-model:value="loginForm.password"
        class="login-input"
        :placeholder="$t('user.password')"
        :aria-label="$t('user.password')"
        type="password"
        @press-enter="() => userSignIn()"
      />
    </a-form-item>
    <a-button type="primary" block @click="userSignIn">{{
      $t('common.signin')
    }}</a-button>
    <a-button
      v-if="oidcEnabled"
      class="login-secondary"
      type="dashed"
      block
      ghost
      @click="oidcSignIn"
      >OIDC {{ $t('common.signin') }}
    </a-button>
  </a-form>
</template>

<script setup lang="ts">
  import { UnwrapRef, reactive, ref, onMounted, computed } from 'vue';
  import { signIn, mfaSignIn, LoginFrom, getOIDCState } from '@/apis/loginApi';
  import router from '@/router';
  import { useUserStore, useMenuStore } from '@/store';
  import { useRoute } from 'vue-router';
  import { useDebounceFn } from '@vueuse/core';
  import { App } from 'ant-design-vue';
  const { message } = App.useApp();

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

  const userSignIn = useDebounceFn(async () => {
    const { data } = await signIn(loginForm);
    if (data.code === 1301) {
      return;
    }
    // 密码正确但启用了 MFA：不发正式 token，进入第二步
    if (data.payload?.mfa_required) {
      mfaForm.ticket = data.payload.ticket;
      mfaForm.user = data.payload.user || loginForm.username;
      mfaForm.code = '';
      mfaRequired.value = true;
      return;
    }
    userStore.USER_STORE(data.payload);
    menuStore.CHANGE_SELECTED(['/home']);
    router.replace('/home');
  }, 200);

  const mfaConfirm = useDebounceFn(async () => {
    if (!mfaForm.code.trim()) return;
    const { data } = await mfaSignIn(mfaForm.ticket, mfaForm.code.trim());
    if (data.code !== 1200) {
      // 动态码错误/票据过期：保留输入视图让用户重试（错误次数由后端限流锁定）
      message.error(data.text);
      return;
    }
    userStore.USER_STORE(data.payload);
    menuStore.CHANGE_SELECTED(['/home']);
    router.replace('/home');
  }, 200);

  const backToLogin = () => {
    mfaRequired.value = false;
    mfaForm.ticket = '';
    mfaForm.code = '';
  };
</script>

<style lang="less" scoped>
  /* 登录页在照片背景上：输入表面与描边都要足够可见，文字对比 >= 4.5:1。 */
  :deep(.login-input.ant-input) {
    height: 40px;
    padding: 8px 12px;
    color: #ffffff;
    font-size: 14px;
    background-color: rgba(15, 23, 42, 0.55);
    border: 1px solid rgba(255, 255, 255, 0.32);
    border-radius: var(--ui-radius);
    transition: border-color 150ms ease, box-shadow 150ms ease,
      background-color 150ms ease;

    &::placeholder {
      color: rgba(255, 255, 255, 0.68);
    }

    &:hover,
    &:focus {
      background-color: rgba(15, 23, 42, 0.72);
      border-color: #6ea8d8;
      box-shadow: 0 0 0 2px rgba(110, 168, 216, 0.28);
    }
  }

  :deep(.login-code.ant-input) {
    letter-spacing: 4px;
    text-align: center;
  }

  :deep(.login-secondary.ant-btn-background-ghost) {
    margin-top: var(--ui-space-2);
    color: rgba(255, 255, 255, 0.92);
    border-color: rgba(255, 255, 255, 0.4);
  }
</style>
