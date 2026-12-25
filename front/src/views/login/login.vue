<template>
  <main class="login-page">
    <div class="login-toolbar">
      <a-button type="text" @click="toggleTheme">{{
        isDark === 'dark' ? $t('common.theme.light') : $t('common.theme.dark')
      }}</a-button>
    </div>
    <section class="login-card" aria-labelledby="login-heading">
      <h1
        id="login-heading"
        class="login-brand"
        :aria-label="`${branding.product_name} ${$t('common.signin')}`"
      >
        <img :src="branding.logo || defaultBrandIcon" alt="" />
        <span>{{ branding.product_name }}</span>
      </h1>
      <p v-if="branding.login_description" class="login-description">{{
        branding.login_description
      }}</p>
      <LoginForm />
    </section>
    <footer class="login-version">{{ Version }}</footer>
  </main>
</template>
<script lang="ts" setup>
  import LoginForm from './login-form.vue';
  import { Version } from '@/config/vars';
  import { branding, defaultBrandIcon } from '@/config/branding';
  import { isDark, toggleTheme } from '@/style/theme';
</script>
<style scoped>
  .login-page {
    min-height: 100dvh;
    display: grid;
    place-items: center;
    padding: 100px 24px 72px;
    background: var(--ui-background);
  }
  .login-toolbar {
    position: absolute;
    top: 24px;
    right: 24px;
    display: flex;
    gap: 8px;
  }
  .login-card {
    width: 100%;
    max-width: 420px;
    padding: 40px;
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: 12px;
  }
  .login-brand {
    display: flex;
    align-items: center;
    gap: 12px;
    color: var(--ui-text);
    font-size: 24px;
    font-weight: 650;
    margin: 0 0 28px;
    line-height: 1.3;
  }
  .login-brand span {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .login-description {
    margin: -12px 0 24px;
    color: var(--ui-text-muted);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    line-height: 1.6;
  }
  .login-brand img {
    flex-shrink: 0;
    object-fit: contain;
    width: 36px;
    height: 36px;
  }
  .login-version {
    position: fixed;
    bottom: 20px;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  @media (max-height: 620px) {
    .login-version {
      position: static;
      margin-top: 16px;
    }
    .login-page {
      padding-block: 84px 20px;
    }
  }
  @media (max-width: 480px) {
    .login-page {
      background: var(--ui-surface);
    }
    .login-card {
      padding: 24px 0;
      border: 0;
    }
    .login-toolbar {
      top: 16px;
      right: 16px;
    }
  }
</style>
