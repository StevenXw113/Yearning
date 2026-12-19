<template>
  <main class="profile-page">
    <PageHeader :title="$t('common.profile.title')" />
    <div class="profile-layout">
      <a-card class="profile-card">
        <a-form
          ref="formRef"
          :model="formItem"
          layout="vertical"
          :rules="rules"
        >
          <div class="profile-fields">
            <a-form-item :label="$t('user.form.user')" name="username">
              <a-input :value="userStore.account.user" disabled />
            </a-form-item>
            <a-form-item :label="$t('user.form.dept')" name="department">
              <a-input v-model:value="formItem.department" />
            </a-form-item>
            <a-form-item :label="$t('user.form.real_name')" name="real_name">
              <a-input v-model:value="formItem.real_name" />
            </a-form-item>
            <a-form-item :label="$t('user.form.email')" name="email">
              <a-input v-model:value="formItem.email" />
            </a-form-item>
          </div>
          <div class="profile-fields profile-section">
            <a-form-item :label="$t('common.theme')" name="theme">
              <a-select v-model:value="formItem.theme" @change="changeTheme">
                <a-select-option value="dark">{{
                  $t('common.theme.dark')
                }}</a-select-option>
                <a-select-option value="light">{{
                  $t('common.theme.light')
                }}</a-select-option>
              </a-select>
            </a-form-item>
            <a-form-item :label="$t('common.lang')" name="lang">
              <a-select v-model:value="formItem.lang" @change="changeLang">
                <a-select-option value="zh_CN">{{
                  $t('common.lang.cn')
                }}</a-select-option>
                <a-select-option value="en_US">{{
                  $t('common.lang.us')
                }}</a-select-option>
              </a-select>
            </a-form-item>
          </div>
          <div class="profile-fields profile-section">
            <a-form-item :label="$t('user.password.new')" name="password">
              <a-input-password
                v-model:value="formItem.password"
                autocomplete="new-password"
              />
            </a-form-item>
            <a-form-item
              :label="$t('user.password.confirm')"
              name="confirm_password"
            >
              <a-input-password
                v-model:value="formItem.confirm_password"
                autocomplete="new-password"
              />
            </a-form-item>
          </div>
          <div class="profile-actions">
            <a-button
              type="primary"
              @click="() => updateUserInfo(formItem, false)"
              >{{ $t('common.save') }}</a-button
            >
          </div>
        </a-form>
      </a-card>
      <MfaCard class="profile-security" />
    </div>
  </main>
</template>

<script lang="ts" setup>
  import { useUserStore } from '@/store';
  import { onMounted, ref } from 'vue';
  import CommonMixins from '@/mixins/common';
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import MfaCard from '@/components/mfa/mfaCard.vue';
  import { RuleObject } from 'ant-design-vue/lib/form/interface';
  import { getUserInfo, RegisterForm, updateUserInfo } from '@/apis/user';
  import { useI18n } from 'vue-i18n';

  const userStore = useUserStore();

  const formItem = ref<RegisterForm>({
    password: '',
    confirm_password: '',
    real_name: '',
    email: '',
    department: '',
    theme: 'dark',
    // lang: 'en_US',
  });

  const changeTheme = (e: any) => {
    localStorage.setItem('theme', e);
    location.reload();
  };

  const changeLang = (e: any) => {
    localStorage.setItem('lang', e);
    location.reload();
  };

  const { t } = useI18n();

  const validPassword = async (_rule: RuleObject, value: string) => {
    const pPattern = /^.*(?=.{6,})(?=.*\d)(?=.*[A-Z])(?=.*[a-z]).*$/;
    if (!pPattern.test(value)) {
      return Promise.reject(t('user.form.valid.password'));
    }
    if (value !== formItem.value.password && value !== '') {
      return Promise.reject('输入的密码不一致');
    } else {
      return Promise.resolve();
    }
  };

  const { regExpPassword } = CommonMixins();

  const rules = {
    password: [{ validator: regExpPassword, trigger: 'blur', required: true }],
    confirm_password: [
      { trigger: 'blur', message: '请确认密码', required: true },
      { required: true, validator: validPassword, trigger: 'blur' },
    ],
  };

  onMounted(async () => {
    const { data } = await getUserInfo();
    formItem.value = data.payload;
    localStorage.getItem('theme') === null
      ? (formItem.value.theme = 'dark')
      : (formItem.value.theme = localStorage.getItem('theme') as string);
    formItem.value.lang =
      localStorage.getItem('lang') || sessionStorage.getItem('lang') || 'zh_CN';
  });
</script>

<style scoped>
  .profile-page {
    max-width: 1120px;
    margin: 0 auto;
  }
  .profile-layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 300px;
    align-items: start;
    gap: 16px;
  }
  .profile-card,
  .profile-security {
    min-width: 0;
  }
  .profile-card :deep(.ant-card-body) {
    padding: 20px;
  }
  .profile-fields {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 16px;
  }
  .profile-fields :deep(.ant-form-item) {
    margin-bottom: 0;
  }
  .profile-fields :deep(.ant-form-item-label) {
    padding-bottom: 6px;
  }
  .profile-section {
    margin-top: 20px;
    padding-top: 20px;
    border-top: 1px solid var(--ui-border);
  }
  .profile-actions {
    display: flex;
    justify-content: flex-end;
    margin-top: 20px;
  }
  .profile-actions .ant-btn {
    min-width: 88px;
  }
  @media (max-width: 1199px) {
    .profile-layout {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  @media (max-width: 575px) {
    .profile-fields {
      grid-template-columns: minmax(0, 1fr);
    }
    .profile-card :deep(.ant-card-body) {
      padding: 16px;
    }
  }
</style>
