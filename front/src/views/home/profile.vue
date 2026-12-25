<template>
  <main class="profile-page">
    <PageHeader :title="$t('common.profile.title')" />
    <a-card class="profile-card">
      <a-descriptions :title="local ? '本地管理员' : '企业身份'" :column="2">
        <a-descriptions-item label="姓名">{{
          profile?.real_name
        }}</a-descriptions-item>
        <a-descriptions-item :label="local ? '本地账号' : 'SSO 账号'">{{
          profile?.login_name
        }}</a-descriptions-item>
        <a-descriptions-item v-if="!local" label="成员 ID">{{
          profile?.sso_user_id
        }}</a-descriptions-item>
        <a-descriptions-item v-if="profile?.department" label="部门">{{
          profile.department
        }}</a-descriptions-item>
      </a-descriptions>
      <a-typography-text type="secondary">{{
        local
          ? '此账号独立于企业统一登录，固定拥有系统管理员权限。'
          : '个人资料由公司统一身份平台维护，登录时更新。'
      }}</a-typography-text>
      <div v-if="local" class="password-action"
        ><a-button @click="passwordOpen = true">修改登录密码</a-button></div
      >
      <LocalPassword
        v-if="local && passwordOpen"
        @close="passwordOpen = false"
      />
      <a-form layout="vertical" :model="formItem">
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
      </a-form>
    </a-card>
    <a-card class="profile-card" title="我的角色" style="margin-top: 16px">
      <a-list
        size="small"
        :data-source="
          roleCatalog.filter((role) => myRoles?.includes(role.value))
        "
      >
        <template #renderItem="{ item }"
          ><a-list-item
            ><a-space wrap
              ><a-tag color="blue">{{ item.label }}</a-tag
              >{{ item.detail }}</a-space
            ></a-list-item
          ></template
        >
      </a-list>
    </a-card>
  </main>
</template>

<script lang="ts" setup>
  import { computed, ref, onMounted } from 'vue';
  import LocalPassword from './LocalPassword.vue';
  const passwordOpen = ref(false);
  import PageHeader from '@/components/pageHeader/pageHeader.vue';
  import { getUserInfo, type UserTableData } from '@/apis/user';
  const profile = ref<UserTableData>();
  const local = computed(() => profile.value?.username === 'local_admin');
  import { getAccess, type Access } from '@/apis/access';
  import { roleCatalog } from '@/apis/access';
  const myRoles = ref<Access['roles']>();
  const formItem = ref({
    theme: localStorage.getItem('theme') || 'light',
    lang:
      localStorage.getItem('lang') || sessionStorage.getItem('lang') || 'zh_CN',
  });
  const changeTheme = (e: any) => {
    localStorage.setItem('theme', e);
    location.reload();
  };

  const changeLang = (e: any) => {
    localStorage.setItem('lang', e);
    location.reload();
  };

  onMounted(async () => {
    const [info, access] = await Promise.all([getUserInfo(), getAccess()]);
    if (info.data.code === 1200) profile.value = info.data.payload.user;
    if (access.data.code === 1200) myRoles.value = access.data.payload.roles;
  });
</script>

<style scoped>
  .password-action {
    margin-top: 16px;
  }
  .profile-page {
    max-width: 1120px;
    margin: 0 auto;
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
  @media (max-width: 575px) {
    .profile-fields {
      grid-template-columns: minmax(0, 1fr);
    }
    .profile-card :deep(.ant-card-body) {
      padding: 16px;
    }
  }
</style>
