<template>
  <a-skeleton v-if="loading" active :paragraph="{ rows: 7 }" />
  <a-alert
    v-else-if="!state"
    type="error"
    show-icon
    :message="t('setting.oidc.loadFailed')"
  >
    <template #action>
      <a-button size="small" @click="load">{{
        t('setting.brand.retry')
      }}</a-button>
    </template>
  </a-alert>
  <div v-else class="oidc-settings">
    <div class="oidc-heading">
      <h3>{{ t('setting.oidc.title') }}</h3>
      <a-badge
        :status="state.active ? 'success' : 'default'"
        :text="
          t(state.active ? 'setting.oidc.active' : 'setting.oidc.inactive')
        "
      />
      <a-tag v-if="state.pending" color="orange">{{
        t('setting.oidc.restart')
      }}</a-tag>
    </div>
    <a-alert
      v-if="state.lock"
      show-icon
      type="info"
      :message="t('setting.oidc.' + state.lock)"
    />
    <div class="oidc-layout">
      <a-form
        layout="vertical"
        :model="draft"
        :disabled="saving || !!state.lock"
        @finish="save"
        @change="feedback = ''"
      >
        <a-form-item>
          <a-space>
            <a-switch
              v-model:checked="draft.enable"
              :aria-label="t('setting.oidc.enable')"
            />
            <span>{{ t('setting.oidc.enable') }}</span>
          </a-space>
        </a-form-item>
        <a-form-item :extra="t('setting.oidc.autoLoginHint')">
          <a-space>
            <a-switch
              v-model:checked="draft.auto_login"
              :aria-label="t('setting.oidc.autoLogin')"
            />
            <span>{{ t('setting.oidc.autoLogin') }}</span>
          </a-space>
        </a-form-item>
        <a-form-item :label="t('setting.oidc.name')" name="display_name">
          <a-input
            v-model:value="draft.display_name"
            :maxlength="64"
            :placeholder="t('setting.oidc.title')"
          />
        </a-form-item>
        <a-form-item
          label="Issuer"
          name="issuer"
          required
          :extra="t('setting.oidc.issuerHint')"
        >
          <a-input
            v-model:value="draft.issuer"
            :maxlength="2048"
            placeholder="https://sso.example.com"
          />
        </a-form-item>
        <a-form-item label="Client ID" name="client_id" required>
          <a-input
            v-model:value="draft.client_id"
            :maxlength="256"
            autocomplete="off"
          />
        </a-form-item>
        <a-form-item
          label="Client Secret"
          :extra="t('setting.oidc.secretHint')"
        >
          <a-badge
            :status="state?.secret_configured ? 'success' : 'warning'"
            :text="
              t(
                state?.secret_configured
                  ? 'setting.oidc.secretOk'
                  : 'setting.oidc.secretMissing',
              )
            "
          />
        </a-form-item>
        <a-form-item
          :label="t('setting.oidc.callback')"
          name="redirect_uri"
          required
        >
          <a-input
            v-model:value="draft.redirect_uri"
            :maxlength="2048"
            placeholder="https://192.168.10.20/sso/callback"
          />
        </a-form-item>
        <a-form-item :label="t('setting.oidc.auth')" name="auth_method">
          <a-select v-model:value="draft.auth_method" :options="methods" />
        </a-form-item>
        <a-form-item :label="t('setting.oidc.scopes')">
          <a-checkbox-group v-model:value="scopes" :options="scopeOptions" />
        </a-form-item>
        <template v-if="!state?.lock">
          <a-alert
            v-if="feedback"
            class="oidc-feedback"
            show-icon
            :type="failed ? 'error' : 'success'"
            :message="feedback"
          />
          <div class="form-actions">
            <a-button
              type="primary"
              html-type="submit"
              :disabled="!dirty"
              :loading="saving"
              >{{ t('setting.save.oidc') }}</a-button
            >
            <a-button :disabled="saving || !dirty" @click="reset">{{
              t('setting.reset')
            }}</a-button>
          </div>
        </template>
      </a-form>
      <aside>
        <h4>{{ t('setting.oidc.register') }}</h4>
        <p>{{ t('setting.oidc.registerHint') }}</p>
        <dl>
          <template v-for="item in endpoints" :key="item.key">
            <dt>{{ t('setting.oidc.' + item.key) }}</dt>
            <dd
              ><a-typography-text
                v-if="item.url"
                :copyable="{ text: item.url }"
                >{{ item.url }}</a-typography-text
              ><span v-else>—</span></dd
            >
          </template>
        </dl>
        <template v-if="!state?.lock">
          <a-divider />
          <p v-if="!issuerReady">{{ t('setting.oidc.needIssuer') }}</p>
          <p>{{ t('setting.oidc.editHint') }}</p>
        </template>
      </aside>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { computed, onMounted, ref, watch } from 'vue';
  import { useI18n } from 'vue-i18n';
  import {
    getOIDCProvider,
    saveOIDCProvider,
    type OIDCProviderState,
    type OIDCSettings,
  } from '@/apis/setting';

  const { t } = useI18n();
  const loading = ref(true);
  const saving = ref(false);
  const feedback = ref('');
  const failed = ref(false);
  const state = ref<OIDCProviderState>();
  const draft = ref<OIDCSettings>({
    enable: false,
    auto_login: false,
    display_name: '',
    issuer: '',
    client_id: '',
    redirect_uri: '',
    auth_method: 'client_secret_basic',
    scopes: 'openid profile email',
  });
  const emit = defineEmits<{ dirty: [value: boolean] }>();
  const baseline = ref('');
  const dirty = computed(
    () => !!baseline.value && baseline.value !== JSON.stringify(draft.value),
  );
  watch(dirty, (value) => emit('dirty', value));
  const methods = ['client_secret_basic', 'client_secret_post'].map(
    (value) => ({ value, label: value }),
  );
  const scopeOptions = ['openid', 'profile', 'email'].map((value) => ({
    value,
    label: value,
    disabled: value === 'openid',
  }));
  const scopes = computed({
    get: () => draft.value.scopes.split(/\s+/),
    set: (values: string[]) => {
      draft.value.scopes = [
        'openid',
        ...values.filter((v) => v !== 'openid'),
      ].join(' ');
    },
  });
  const issuerReady = computed(
    () =>
      !!state.value?.trusted_issuer &&
      state.value.trusted_issuer === draft.value.issuer.trim(),
  );
  function httpsURL(raw: string) {
    try {
      const url = new URL(raw);
      if (
        url.protocol === 'https:' &&
        !url.username &&
        !url.password &&
        /^https:\/\/[^/\\\s@?#]+(?:\/[^\\\s?#]*)?$/.test(raw)
      )
        return url;
    } catch {
      /* Incomplete input has no usable URL. */
    }
    return undefined;
  }
  const callbackOrigin = computed(() => {
    const value = draft.value.redirect_uri.trim();
    const url = httpsURL(value);
    // URL.origin drops :443, but SSO compares the registered addresses literally.
    return url && /^https:\/\/[^/]+\/sso\/callback$/.test(value)
      ? value.slice(0, -'/sso/callback'.length)
      : '';
  });
  const endpoints = computed(() =>
    [
      { key: 'callback', path: '/sso/callback' },
      { key: 'logout', path: '/sso/signed-out' },
      { key: 'backchannel', path: '/sso/oidc-backchannel-logout' },
    ].map(({ key, path }) => ({
      key,
      url: callbackOrigin.value ? callbackOrigin.value + path : '',
    })),
  );

  function reset() {
    if (!state.value) return;
    draft.value = { ...state.value.settings };
    if (
      !draft.value.redirect_uri &&
      !state.value.lock &&
      location.protocol === 'https:'
    ) {
      draft.value.redirect_uri = `${location.origin}/sso/callback`;
    }
    baseline.value = JSON.stringify(draft.value);
    feedback.value = '';
  }
  async function load() {
    loading.value = true;
    try {
      const { data } = await getOIDCProvider();
      if (data.code === 1200) {
        state.value = data.payload;
        reset();
      }
    } catch {
      state.value = undefined;
    } finally {
      loading.value = false;
    }
  }
  async function save() {
    if (!dirty.value || !state.value || state.value.lock || saving.value)
      return;
    const p = { ...draft.value };
    p.issuer = p.issuer.trim();
    p.client_id = p.client_id.trim();
    p.redirect_uri = p.redirect_uri.trim();
    p.display_name = p.display_name.trim();
    failed.value = true;
    if (
      !httpsURL(p.issuer) ||
      p.issuer.endsWith('/') ||
      p.issuer.endsWith('/api/sso/v1') ||
      p.issuer.includes('/.well-known/')
    ) {
      feedback.value = t('setting.oidc.invalidIssuer');
      return;
    }
    if (!p.client_id || !callbackOrigin.value) {
      feedback.value = t(
        !p.client_id
          ? 'setting.oidc.clientRequired'
          : 'setting.oidc.invalidCallback',
      );
      return;
    }
    if (p.enable && (!issuerReady.value || !state.value.secret_configured)) {
      feedback.value = t(
        !issuerReady.value
          ? 'setting.oidc.needIssuer'
          : 'setting.oidc.secretHint',
      );
      return;
    }
    saving.value = true;
    feedback.value = '';
    try {
      const { data } = await saveOIDCProvider(p);
      if (data.code !== 1200) {
        feedback.value = data.text || t('setting.oidc.saveFailed');
        return;
      }
      state.value = data.payload;
      reset();
      failed.value = false;
      feedback.value = t(
        data.payload.pending
          ? 'setting.oidc.pending'
          : data.payload.active
            ? 'setting.oidc.saved'
            : 'setting.oidc.draft',
      );
    } catch {
      feedback.value = t('setting.oidc.saveFailed');
    } finally {
      saving.value = false;
    }
  }
  onMounted(load);
</script>

<style scoped>
  .oidc-settings {
    max-width: 1080px;
  }
  .oidc-heading {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    align-items: center;
    margin: 6px 0 18px;
  }
  .oidc-heading h3,
  aside h4 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
  }
  .oidc-layout {
    display: grid;
    grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr);
    align-items: start;
    gap: 24px;
    margin-top: 16px;
  }
  .oidc-layout :deep(.ant-form-item) {
    margin-bottom: 16px;
  }
  .oidc-layout :deep(.ant-form-item-extra) {
    margin-top: 4px;
    min-height: 0;
    font-size: 13px;
  }
  aside {
    padding: 20px;
    background: var(--ui-surface-2);
    border-radius: 8px;
    overflow-wrap: anywhere;
  }
  aside p {
    margin: 8px 0 0;
    color: var(--ui-text-muted);
    font-size: 13px;
  }
  dl {
    margin-bottom: 0;
  }
  dt {
    font-weight: 500;
    margin-top: 16px;
  }
  dd {
    margin: 4px 0 0;
  }
  dd :deep(.ant-typography) {
    font-family: ui-monospace, monospace;
    font-size: 13px;
    overflow-wrap: anywhere;
  }
  .oidc-feedback {
    margin-bottom: 12px;
  }
  @container editor (max-width: 704px) {
    .oidc-layout {
      grid-template-columns: minmax(0, 1fr);
      gap: 24px;
    }
  }
</style>
