<template>
  <main class="login-page">
    <section class="login-story" aria-labelledby="product-heading">
      <div class="login-brand"
        ><img :src="logoUrl" alt="" /><span>Yearning</span></div
      >
      <div class="story-content"
        ><span class="story-eyebrow">DATABASE OPERATIONS</span
        ><h1 id="product-heading">{{ $t('common.login.headline') }}</h1
        ><p class="story-description">{{ $t('common.login.description') }}</p>
        <ul class="story-features"
          ><li
            ><SafetyCertificateOutlined /><div
              ><strong>{{ $t('common.login.audit') }}</strong
              ><span>{{ $t('common.login.auditHint') }}</span></div
            ></li
          ><li
            ><DatabaseOutlined /><div
              ><strong>{{ $t('common.login.sources') }}</strong
              ><span>{{ $t('common.login.sourcesHint') }}</span></div
            ></li
          ><li
            ><ApartmentOutlined /><div
              ><strong>{{ $t('common.login.workflow') }}</strong
              ><span>{{ $t('common.login.workflowHint') }}</span></div
            ></li
          ></ul
        >
      </div>
      <div class="story-footer"
        ><span>{{ $t('common.workspace.subtitle') }}</span
        ><span>{{ Version }}</span></div
      >
    </section>
    <section class="login-workspace">
      <div class="login-toolbar"
        ><a-button
          type="text"
          :aria-label="
            isDark === 'dark'
              ? $t('common.theme.light')
              : $t('common.theme.dark')
          "
          @click="toggleTheme"
          >{{
            isDark === 'dark'
              ? $t('common.theme.light')
              : $t('common.theme.dark')
          }}</a-button
        ><a-button v-if="is_register" @click="is_open = true">{{
          $t('user.form.title')
        }}</a-button></div
      >
      <div class="login-card"
        ><div class="login-mobile-brand"
          ><img :src="logoUrl" alt="" />Yearning</div
        ><h2>{{ $t('common.login.welcome') }}</h2
        ><p class="login-description">{{ $t('common.login.continue') }}</p
        ><LoginForm
      /></div>
      <p class="login-footer">{{ $t('common.login.footer') }}</p>
    </section>
    <a-modal
      v-model:open="is_open"
      :title="$t('user.form.title')"
      :footer="null"
      ><Register :is-manager="false" @registered="is_open = false"
    /></a-modal>
  </main>
</template>
<script lang="ts" setup>
  import { ref, onMounted } from 'vue';
  import {
    SafetyCertificateOutlined,
    DatabaseOutlined,
    ApartmentOutlined,
  } from '@ant-design/icons-vue';
  import LoginForm from './login-form.vue';
  import { Version } from '@/config/vars';
  import Register from '@/components/user/registerForm.vue';
  import { systemRegisterState } from '@/apis/loginApi';
  import { isDark, toggleTheme } from '@/style/theme';
  const logoUrl = import.meta.env.BASE_URL + 'icon.png';
  const is_register = ref(false);
  const is_open = ref(false);
  onMounted(async () => {
    const { data } = await systemRegisterState();
    is_register.value = data.payload.reg;
  });
</script>
<style scoped>
  .login-page {
    display: grid;
    grid-template-columns: minmax(360px, 0.95fr) minmax(0, 1.05fr);
    min-height: 100dvh;
    background: var(--ui-surface);
  }
  .login-story {
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    gap: 56px;
    padding: 44px clamp(32px, 5vw, 80px);
    background: #12243b;
    color: #fff;
  }
  .login-brand {
    display: flex;
    align-items: center;
    gap: 12px;
    font-size: 25px;
    font-weight: 650;
    letter-spacing: -0.7px;
  }
  .login-brand img {
    width: 36px;
    height: 36px;
  }
  .story-content {
    max-width: 460px;
    margin: 0 auto;
  }
  .story-eyebrow {
    color: #91baff;
    font-size: 11px;
    letter-spacing: 2.5px;
    font-weight: 600;
  }
  .story-content h1 {
    margin: 20px 0;
    color: #fff;
    font-size: clamp(30px, 3vw, 44px);
    line-height: 1.4;
    letter-spacing: -1px;
    text-wrap: balance;
  }
  .story-description {
    color: #becbdb;
    font-size: 15px;
    line-height: 1.9;
    max-width: 400px;
  }
  .story-features {
    display: grid;
    gap: 26px;
    padding: 0;
    margin: 44px 0 0;
    list-style: none;
  }
  .story-features li {
    display: flex;
    align-items: flex-start;
    gap: 16px;
  }
  .story-features .anticon {
    display: grid;
    place-items: center;
    width: 40px;
    height: 40px;
    flex-shrink: 0;
    background: #213853;
    border: 1px solid #344b67;
    border-radius: 10px;
    color: #adceff;
    font-size: 19px;
  }
  .story-features strong {
    display: block;
    margin: 0 0 5px;
    font-size: 14px;
    font-weight: 500;
  }
  .story-features li span:not(.anticon) {
    color: #becbdb;
    font-size: 12px;
    line-height: 1.7;
  }
  .story-footer {
    display: flex;
    justify-content: space-between;
    gap: 16px;
    color: #a9bcd2;
    font-size: 11px;
  }
  .login-workspace {
    display: flex;
    position: relative;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 48px;
    padding: 96px 32px 40px;
    min-width: 0;
  }
  .login-toolbar {
    position: absolute;
    top: 28px;
    right: 28px;
    display: flex;
    gap: 8px;
  }
  .login-card {
    width: 100%;
    max-width: 360px;
  }
  .login-card h2 {
    color: var(--ui-text);
    font-size: 28px;
    font-weight: 650;
    letter-spacing: -0.5px;
    margin: 0 0 8px;
  }
  .login-description {
    color: var(--ui-text-muted);
    margin: 0 0 36px;
    font-size: 14px;
  }
  .login-footer {
    color: var(--ui-text-muted);
    font-size: 12px;
    text-align: center;
    margin: 0;
  }
  .login-mobile-brand {
    display: none;
  }
  @media (max-width: 850px) {
    .login-page {
      grid-template-columns: minmax(0, 1fr);
    }
    .login-story {
      display: none;
    }
    .login-workspace {
      padding: 112px 24px 40px;
      min-height: 100dvh;
    }
    .login-toolbar {
      top: 20px;
      right: 16px;
    }
    .login-mobile-brand {
      display: flex;
      gap: 10px;
      align-items: center;
      color: var(--ui-text);
      font-size: 22px;
      font-weight: 650;
      margin-bottom: 40px;
    }
    .login-mobile-brand img {
      width: 32px;
      height: 32px;
    }
    .login-card h2 {
      font-size: 26px;
    }
  }
</style>
