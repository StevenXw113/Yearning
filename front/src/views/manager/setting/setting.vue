<template>
  <PageHeader :title="title.title"></PageHeader>
  <a-card>
    <a-alert
      v-if="loadError"
      type="error"
      :message="$t('setting.brand.loadError')"
      show-icon
    >
      <template #action
        ><a-button size="small" @click="currentPage">{{
          $t('setting.brand.retry')
        }}</a-button></template
      >
    </a-alert>
    <a-skeleton v-else-if="!loaded" active :paragraph="{ rows: 6 }" />
    <a-tabs v-else v-model:activeKey="activeKey">
      <a-tab-pane key="basic" :tab="$t('setting.basic')"><Basic /></a-tab-pane>
      <a-tab-pane key="advanced" :tab="$t('setting.adv')"
        ><Advanced
      /></a-tab-pane>
      <a-tab-pane key="ai" tab="AI"> <AI /></a-tab-pane>
      <a-tab-pane key="brand" :tab="$t('setting.brand')">
        <BrandSettings v-model:brand="config.brand" :loaded="loaded" />
      </a-tab-pane>
    </a-tabs>
  </a-card>
</template>

<script lang="ts" setup>
  import Basic from './basic.vue';
  import Advanced from './advanced.vue';
  import AI from './ai.vue';
  import BrandSettings from './brand.vue';
  import { getSettingInfo, Settings } from '@/apis/setting';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { onMounted, ref, provide } from 'vue';
  import type { Dayjs } from 'dayjs';
  import { useI18n } from 'vue-i18n';

  const { t } = useI18n({});

  const activeKey = ref('basic');
  const loaded = ref(false);
  const loadError = ref(false);

  const title = {
    title: t('setting.title'),
  };

  const config = ref({
    brand: {
      product_name: 'Yearning',
      login_description: '',
      logo: '',
      favicon: '',
    },
    message: {},
    other: {
      limit: 0,
      export: false,
    },
  } as Settings);

  function normalizeArray<T>(value: unknown, fallback: T[] = []): T[] {
    return Array.isArray(value) ? (value as T[]) : fallback;
  }

  const normalizeSettings = (settings: Settings): Settings => {
    settings.brand = settings.brand || {
      product_name: 'Yearning',
      login_description: '',
      logo: '',
      favicon: '',
    };
    settings.other = settings.other || ({} as Settings['other']);
    settings.other.idc = normalizeArray(settings.other.idc);
    settings.other.production_audit_tags = normalizeArray(
      settings.other.production_audit_tags,
      ['production', 'pre-production'],
    );
    settings.other.query_expire = normalizeArray<Dayjs>(
      settings.other.query_expire,
    );
    settings.other.overdue = normalizeArray<Dayjs>(settings.other.overdue);
    return settings;
  };

  const currentPage = async () => {
    loaded.value = false;
    loadError.value = false;
    try {
      const { data } = await getSettingInfo();
      if (data.code !== 1200) throw new Error(data.text);
      config.value = normalizeSettings(data.payload);
      loaded.value = true;
    } catch {
      loadError.value = true;
    }
  };

  provide('config', config);

  onMounted(() => {
    currentPage();
  });
</script>
