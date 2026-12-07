<template>
  <a-row>
    <a-col :xs="24" :lg="16" :xl="12">
      <a-form
        ref="form"
        class="brand-form"
        layout="horizontal"
        label-align="left"
        :label-col="{ xs: { span: 24 }, sm: { span: 4 } }"
        :wrapper-col="{ xs: { span: 24 }, sm: { span: 20 } }"
        label-wrap
        :model="draft"
        :rules="rules"
        :disabled="!loaded || saving"
        @finish="save"
      >
        <a-form-item
          name="product_name"
          :label="t('setting.brand.productName')"
          :extra="t('setting.brand.nameHelp')"
        >
          <a-input
            v-model:value="draft.product_name"
            :maxlength="64"
            show-count
          />
        </a-form-item>
        <a-form-item
          name="login_description"
          :label="t('setting.brand.loginDescription')"
          :extra="t('setting.brand.descriptionHelp')"
        >
          <a-textarea
            v-model:value="draft.login_description"
            :maxlength="256"
            :rows="2"
            show-count
          />
        </a-form-item>
        <a-form-item
          v-for="key in imageKeys"
          :key="key"
          :label="t('setting.brand.' + key)"
          :extra="t('setting.brand.' + key + 'Help')"
        >
          <div class="brand-image-control">
            <div
              class="brand-image-preview"
              :class="{ 'brand-favicon-preview': key === 'favicon' }"
            >
              <img
                :src="draft[key] || defaultBrandIcon"
                :alt="t('setting.brand.' + key + 'Preview')"
              />
            </div>
            <a-upload
              :accept="
                key === 'logo'
                  ? '.png,.jpg,.jpeg,image/png,image/jpeg'
                  : '.png,.ico,image/png,image/x-icon,image/vnd.microsoft.icon'
              "
              :show-upload-list="false"
              :before-upload="(file: File) => selectImage(file, key)"
              :disabled="!loaded || saving || reading"
            >
              <a-button
                :aria-label="
                  t('setting.brand.' + key) + ' ' + t('setting.brand.upload')
                "
                >{{ t('setting.brand.upload') }}</a-button
              >
            </a-upload>
            <a-button
              :disabled="!draft[key] || !loaded || saving || reading"
              @click="draft[key] = ''"
              >{{ t('setting.brand.reset') }}</a-button
            >
          </div>
        </a-form-item>
        <p class="brand-help">{{ t('setting.brand.assets') }}</p>
        <a-alert
          v-if="feedback"
          :type="feedbackType"
          :message="feedback"
          show-icon
          class="brand-feedback"
        />
        <div class="brand-actions">
          <a-button :disabled="!loaded || saving || reading" @click="preview">{{
            t('setting.brand.impact')
          }}</a-button>
          <a-button
            type="primary"
            html-type="submit"
            :loading="saving"
            :disabled="!loaded || reading"
            >{{ t('common.save') }}</a-button
          >
        </div>
      </a-form>
    </a-col>
  </a-row>
  <a-modal
    v-model:open="previewOpen"
    :title="t('setting.brand.impact')"
    :footer="null"
    :width="720"
  >
    <p class="brand-help">{{ t('setting.brand.impactHelp') }}</p>
    <div class="brand-impact">
      <table>
        <thead>
          <tr>
            <th scope="col">{{ t('setting.brand.location') }}</th>
            <th scope="col">{{ t('setting.brand.current') }}</th>
            <th scope="col">{{ t('setting.brand.draft') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <th scope="row">{{ t('setting.brand.nameLocations') }}</th>
            <td>{{ brand.product_name }}</td>
            <td>{{ normalizedDraft.product_name }}</td>
          </tr>
          <tr>
            <th scope="row">{{ t('setting.brand.descriptionLocation') }}</th>
            <td>{{ brand.login_description || t('setting.brand.empty') }}</td>
            <td>{{
              normalizedDraft.login_description || t('setting.brand.empty')
            }}</td>
          </tr>
          <tr v-for="key in imageKeys" :key="key">
            <th scope="row">{{
              t(
                key === 'logo'
                  ? 'setting.brand.logoLocations'
                  : 'setting.brand.faviconLocation',
              )
            }}</th>
            <td
              ><img
                class="impact-icon"
                :src="brand[key] || defaultBrandIcon"
                :alt="t('setting.brand.' + key + 'Preview')"
            /></td>
            <td
              ><img
                class="impact-icon"
                :src="draft[key] || defaultBrandIcon"
                :alt="t('setting.brand.' + key + 'Preview')"
            /></td>
          </tr>
        </tbody>
      </table>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
  import { computed, nextTick, reactive, ref, watch } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { FormInstance } from 'ant-design-vue';
  import { updateBrand } from '@/apis/setting';
  import type { Brand } from '@/apis/setting';
  import { applyBranding, defaultBrandIcon } from '@/config/branding';

  const props = defineProps<{ brand: Brand; loaded: boolean }>();
  const emit = defineEmits<{ 'update:brand': [brand: Brand] }>();
  const { t } = useI18n();
  const form = ref<FormInstance>();
  const imageKeys = ['logo', 'favicon'] as const;
  const draft = reactive<Brand>({
    product_name: '',
    login_description: '',
    logo: '',
    favicon: '',
  });
  const saving = ref(false);
  const reading = ref(false);
  const previewOpen = ref(false);
  const feedback = ref('');
  const feedbackType = ref<'success' | 'error'>('success');
  watch(
    () => props.brand,
    (brand) => Object.assign(draft, brand),
    { immediate: true },
  );
  watch(draft, () => {
    feedback.value = '';
  });

  const normalizedDraft = computed<Brand>(() => ({
    product_name: draft.product_name.trim(),
    login_description: draft.login_description.trim(),
    logo: draft.logo,
    favicon: draft.favicon,
  }));
  const rules = computed(() => ({
    product_name: [
      {
        validator: async () => {
          const name = normalizedDraft.value.product_name;
          if (
            !name ||
            [...name].length > 64 ||
            /[\u0000-\u001f\u007f-\u009f]/u.test(name)
          ) {
            throw new Error(t('setting.brand.nameInvalid'));
          }
        },
        trigger: 'blur',
      },
    ],
    login_description: [
      {
        validator: async () => {
          if ([...normalizedDraft.value.login_description].length > 256) {
            throw new Error(t('setting.brand.descriptionInvalid'));
          }
        },
        trigger: 'blur',
      },
    ],
  }));

  async function selectImage(file: File, key: 'logo' | 'favicon') {
    if (!props.loaded || saving.value || reading.value) return false;
    const extension = file.name.split('.').pop()?.toLowerCase();
    const mime =
      extension === 'png'
        ? 'image/png'
        : key === 'logo' && (extension === 'jpg' || extension === 'jpeg')
          ? 'image/jpeg'
          : key === 'favicon' && extension === 'ico'
            ? 'image/x-icon'
            : '';
    const maxBytes = (key === 'logo' ? 256 : 64) * 1024;
    if (!mime || file.size === 0 || file.size > maxBytes) {
      feedbackType.value = 'error';
      feedback.value = t('setting.brand.imageError');
      return false;
    }
    reading.value = true;
    try {
      const value = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () =>
          typeof reader.result === 'string'
            ? resolve(reader.result)
            : reject(new Error());
        reader.onerror = () => reject(new Error());
        reader.readAsDataURL(file);
      });
      draft[key] = `data:${mime};base64,${value.split(',')[1]}`;
    } catch {
      feedbackType.value = 'error';
      feedback.value = t('setting.brand.imageReadError');
    } finally {
      reading.value = false;
    }
    return false;
  }

  async function preview() {
    if (!props.loaded || saving.value || reading.value) return;
    try {
      await form.value?.validate();
      previewOpen.value = true;
    } catch {
      // The form displays validation errors beside the corresponding fields.
    }
  }

  async function save() {
    if (!props.loaded || saving.value || reading.value) return;
    saving.value = true;
    feedback.value = '';
    try {
      const { data } = await updateBrand(normalizedDraft.value);
      if (data.code !== 1200)
        throw new Error(data.text || t('setting.brand.saveError'));
      emit('update:brand', data.payload);
      applyBranding(data.payload);
      // Wait for the prop watcher to normalize the draft before showing success.
      await nextTick();
      feedbackType.value = 'success';
      feedback.value = t('setting.brand.saved');
    } catch (error) {
      feedbackType.value = 'error';
      feedback.value =
        error instanceof Error ? error.message : t('setting.brand.saveError');
    } finally {
      saving.value = false;
    }
  }
</script>

<style scoped>
  .brand-form :deep(.ant-form-item) {
    margin-bottom: 12px;
  }
  .brand-form :deep(.ant-form-item-row) {
    flex-wrap: nowrap;
  }
  .brand-form :deep(.ant-form-item-label > label) {
    font-size: 12px;
  }
  .brand-form :deep(.ant-form-item-control) {
    min-width: 0;
  }
  .brand-form :deep(.ant-form-item-extra) {
    min-height: 0;
    margin-top: 2px;
    line-height: 1.5;
  }
  .brand-help {
    margin: 0 0 10px;
    color: var(--ui-text-muted);
    font-size: 12px;
    line-height: 1.5;
  }
  .brand-feedback {
    margin-bottom: 10px;
  }
  .brand-image-control {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }
  .brand-image-preview {
    display: grid;
    place-items: center;
    width: 48px;
    height: 48px;
    border: 1px solid var(--ui-border);
    border-radius: 6px;
    background: var(--ui-background);
  }
  .brand-image-preview img {
    width: 32px;
    height: 32px;
    object-fit: contain;
  }
  .brand-favicon-preview img {
    width: 24px;
    height: 24px;
  }
  .impact-icon {
    width: 40px;
    height: 40px;
    object-fit: contain;
  }
  .brand-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 12px;
  }
  .brand-impact {
    overflow-x: auto;
  }
  table {
    width: 100%;
    table-layout: fixed;
    border-collapse: collapse;
  }
  th,
  td {
    padding: 8px;
    border: 1px solid var(--ui-border);
    text-align: left;
    vertical-align: top;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  th {
    font-weight: 500;
  }
  @media (max-width: 575px) {
    .brand-form :deep(.ant-form-item-row) {
      flex-wrap: wrap;
    }
    .brand-form :deep(.ant-form-item-label) {
      padding-bottom: 4px;
    }
  }
</style>
