<template>
  <PageHeader :title="t('setting.title')" />
  <a-alert
    v-if="loadError"
    type="error"
    :message="t('setting.brand.loadError')"
    show-icon
  >
    <template #action
      ><a-button size="small" @click="load">{{
        t('setting.brand.retry')
      }}</a-button></template
    >
  </a-alert>
  <a-skeleton v-else-if="!config" active :paragraph="{ rows: 8 }" />
  <div v-else class="settings-page">
    <div class="settings-sheet">
      <nav class="settings-index" :aria-label="t('setting.index')">
        <div class="index-list">
          <button
            v-for="item in sections"
            :key="item.key"
            type="button"
            :aria-controls="`settings-${item.key}`"
            :aria-current="active === item.key ? 'location' : undefined"
            @click="jump(item.key)"
          >
            <component :is="item.icon" aria-hidden="true" />
            {{ item.label }}
            <span
              v-if="dirty[item.key]"
              class="edit-mark"
              :aria-label="t('setting.unsaved')"
              :title="t('setting.unsaved')"
              role="img"
            />
          </button>
        </div>
        <label class="index-select"
          >{{ t('setting.index') }}
          <select
            :value="active"
            @change="jump(($event.target as HTMLSelectElement).value)"
          >
            <option v-for="item in sections" :key="item.key" :value="item.key"
              >{{ item.label
              }}{{
                dirty[item.key] ? ' · ' + t('setting.unsaved') : ''
              }}</option
            >
          </select>
        </label>
      </nav>
      <div ref="content" class="settings-content">
        <section
          v-for="{ key, label } in sections"
          :id="`settings-${key}`"
          :key="key"
          class="settings-section"
          :aria-labelledby="`title-${key}`"
        >
          <header class="section-heading">
            <h2 :id="`title-${key}`" tabindex="-1">{{ label }}</h2>
            <span v-if="dirty[key]">{{ t('setting.unsaved') }}</span>
          </header>
          <SettingsEditor
            v-if="key === 'message' || key === 'other'"
            :section="key"
            v-model="config"
            @dirty="dirty[key] = $event"
          />
          <OIDCProvider
            v-else-if="key === 'oidc'"
            @dirty="dirty.oidc = $event"
          />
          <BrandSettings
            v-else-if="key === 'brand'"
            v-model:brand="config.brand"
            loaded
            @dirty="dirty.brand = $event"
          />
          <Cleanup v-else />
        </section>
      </div>
    </div>
  </div>
</template>
<script lang="ts" setup>
  import { computed, ref, reactive, onMounted } from 'vue';
  import { onBeforeRouteLeave } from 'vue-router';
  import { useEventListener, useResizeObserver } from '@vueuse/core';
  import {
    BellOutlined,
    ControlOutlined,
    SafetyCertificateOutlined,
    PictureOutlined,
    DeleteOutlined,
  } from '@ant-design/icons-vue';
  import { useI18n } from 'vue-i18n';
  import { getSettingInfo, type Settings } from '@/apis/setting';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import SettingsEditor from './editor.vue';
  import OIDCProvider from './oidc.vue';
  import BrandSettings from './brand.vue';
  import Cleanup from './cleanup.vue';

  const { t } = useI18n();
  const config = ref<Settings>();
  const loadError = ref(false);
  const content = ref<HTMLElement>();
  const sections = computed(
    () =>
      [
        {
          key: 'message',
          label: t('setting.message.push'),
          icon: BellOutlined,
        },
        { key: 'other', label: t('setting.adv'), icon: ControlOutlined },
        {
          key: 'oidc',
          label: 'OIDC Provider',
          icon: SafetyCertificateOutlined,
        },
        { key: 'brand', label: t('setting.brand'), icon: PictureOutlined },
        {
          key: 'cleanup',
          label: t('setting.data.clear'),
          icon: DeleteOutlined,
        },
      ] as const,
  );
  const dirty = reactive<Record<string, boolean>>({});
  const hasEdits = computed(() => Object.values(dirty).some(Boolean));
  const active = ref('message');
  function jump(key: string) {
    const target = document.getElementById(`settings-${key}`);
    if (!target) return;
    target.querySelector('h2')?.focus({ preventScroll: true });
    const inset = parseFloat(
      getComputedStyle(target).getPropertyValue('--jump-offset'),
    );
    window.scrollBy({ top: target.getBoundingClientRect().top - inset });
    active.value = key;
  }
  function syncSection() {
    const list = content.value;
    if (!list) return;
    const offset =
      parseFloat(getComputedStyle(list).getPropertyValue('--jump-offset')) + 32;
    let current = 0;
    for (const [index, section] of Array.from(list.children).entries()) {
      if (section.getBoundingClientRect().top <= offset) current = index;
    }
    if (
      window.innerHeight + window.scrollY >=
      document.documentElement.scrollHeight - 1
    ) {
      // Short sections may share the same final scroll position. Honor an explicit jump.
      const focused = Array.from(list.children).findIndex(
        (el) =>
          el.querySelector('h2') === document.activeElement &&
          el.getBoundingClientRect().top >= offset - 34,
      );
      current = focused >= 0 ? focused : list.children.length - 1;
    }
    active.value = sections.value[current].key;
  }
  useEventListener(window, 'scroll', syncSection, { passive: true });
  useResizeObserver(content, syncSection);
  useEventListener(window, 'beforeunload', (event) => {
    if (hasEdits.value) {
      event.preventDefault();
      event.returnValue = true;
    }
  });
  onBeforeRouteLeave(
    (to) =>
      to.name === 'login' ||
      !hasEdits.value ||
      window.confirm(t('setting.leave')),
  );
  async function load() {
    loadError.value = false;
    try {
      const { data } = await getSettingInfo();
      if (data.code !== 1200) throw new Error(data.text);
      const settings = data.payload;
      settings.brand ||= {
        product_name: 'Yearning',
        login_description: '',
        logo: '',
        favicon: '',
      };
      settings.message ||= {} as Settings['message'];
      settings.other ||= {} as Settings['other'];
      if (!Array.isArray(settings.other.idc)) settings.other.idc = [];
      if (!Array.isArray(settings.other.production_audit_tags))
        settings.other.production_audit_tags = ['production', 'pre-production'];
      config.value = settings;
    } catch {
      loadError.value = true;
    }
  }
  onMounted(load);
</script>
<style scoped>
  .settings-page {
    container: settings / inline-size;
  }
  .settings-sheet {
    display: grid;
    grid-template-columns: 196px minmax(0, 1fr);
    background: var(--ui-surface);
    border: 1px solid var(--ui-border);
    border-radius: var(--ui-radius);
    color: var(--ui-text);
  }
  .settings-index {
    position: sticky;
    align-self: start;
    top: 72px;
    padding: 24px 12px;
  }
  .index-list {
    display: grid;
    gap: 4px;
  }
  .index-list button {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 44px;
    background: none;
    border: 0;
    border-radius: 6px;
    color: var(--ui-text-muted);
    font: inherit;
    text-align: left;
    cursor: pointer;
    padding: 8px 12px;
  }
  .index-list button:hover {
    background: var(--ui-row-hover);
    color: var(--ui-text);
  }
  .index-list button[aria-current] {
    background: var(--ui-accent-soft);
    color: var(--ui-focus);
    font-weight: 600;
  }
  .index-list :deep(.anticon) {
    font-size: 16px;
  }
  .index-select {
    display: none;
  }
  .edit-mark {
    margin-inline-start: auto;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--ui-focus);
    flex-shrink: 0;
  }
  .settings-content {
    --jump-offset: 56px;
    border-inline-start: 1px solid var(--ui-border);
    min-width: 0;
    padding-inline: clamp(24px, 3cqi, 44px);
  }
  .settings-section {
    max-width: 1040px;
    padding: 28px 0 32px;
    container: editor / inline-size;
  }
  .settings-section + .settings-section {
    border-top: 1px solid var(--ui-border);
  }
  .section-heading {
    display: flex;
    align-items: center;
    gap: 16px;
    margin-bottom: 20px;
  }
  .section-heading h2 {
    margin: 0;
    font-size: 18px;
    line-height: 1.5;
    font-weight: 600;
    color: var(--ui-text);
  }
  .section-heading span {
    color: var(--ui-focus);
    font-size: 13px;
  }
  .settings-section :deep(.ant-form-item) {
    margin-bottom: 16px;
    min-width: 0;
  }
  .settings-section :deep(.ant-form-item-extra) {
    min-height: 0;
    color: var(--ui-text-muted);
    font-size: 13px;
    margin-top: 5px;
  }
  .settings-section :deep(.form-grid) {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 24px;
  }
  .settings-section :deep(.form-actions) {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    margin-top: 8px;
  }
  .settings-section :deep(.ant-form-item-label > label) {
    height: auto;
    white-space: normal;
  }
  .settings-section :deep(:is(input, button, textarea, select)) {
    scroll-margin-top: calc(var(--jump-offset) + 44px);
  }
  @container settings (max-width: 855px) {
    .settings-sheet {
      display: block;
    }
    .settings-index {
      top: 56px;
      z-index: 10;
      padding: 8px 16px;
      border-bottom: 1px solid var(--ui-border);
      background: var(--ui-surface);
      border-radius: var(--ui-radius) var(--ui-radius) 0 0;
    }
    .index-list {
      display: none;
    }
    .index-select {
      display: flex;
      align-items: center;
      gap: 8px;
      color: var(--ui-text-muted);
      font-size: 13px;
    }
    .index-select select {
      flex: 1;
      width: 0;
      height: 40px;
      padding-inline: 8px;
      font: inherit;
      font-size: 14px;
      font-weight: 600;
      color: var(--ui-text);
      background: var(--ui-surface-2);
      border: 1px solid var(--ui-control-border);
      border-radius: 6px;
    }
    .settings-content {
      --jump-offset: 113px;
      border: 0;
      padding-inline: 16px;
    }
    .settings-section {
      padding-block: 22px;
    }
  }
  @media (pointer: coarse) {
    .settings-section :deep(.ant-switch::before) {
      content: '';
      position: absolute;
      inset: -10px 0;
    }
    .settings-section :deep(.ant-btn) {
      min-height: 40px;
    }
  }
  @container editor (max-width: 580px) {
    .settings-section :deep(.form-grid) {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
