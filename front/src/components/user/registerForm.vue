<template>
  <!-- 标签与输入框同排（antd 默认横向布局）；不给标签设固定宽度，长标签自动撑开，不会被输入框截断 -->
  <a-form ref="formRef" :model="registerForm" :rules="rules">
    <a-form-item :label="$t('user.form.user')" name="username" has-feedback>
      <a-input v-model:value="registerForm.username"></a-input>
    </a-form-item>
    <a-form-item :label="$t('user.form.password')" name="password" has-feedback>
      <a-input v-model:value="registerForm.password" type="password"></a-input>
    </a-form-item>
    <a-form-item
      :label="$t('user.form.confirm')"
      name="confirm_password"
      has-feedback
    >
      <a-input
        v-model:value="registerForm.confirm_password"
        type="password"
      ></a-input>
    </a-form-item>
    <a-form-item
      :label="$t('user.form.real_name')"
      name="real_name"
      has-feedback
    >
      <a-input v-model:value="registerForm.real_name"></a-input>
    </a-form-item>
    <a-form-item :label="$t('user.form.dept')" name="department" has-feedback>
      <a-input v-model:value="registerForm.department"></a-input>
    </a-form-item>
    <a-form-item :label="$t('user.form.email')" name="email" has-feedback>
      <a-input v-model:value="registerForm.email"></a-input>
    </a-form-item>
    <a-form-item :label="$t('common.action')">
      <a-button type="primary" :loading="registering" @click="registered">{{
        $t('user.form.title')
      }}</a-button>
    </a-form-item>
  </a-form>
</template>

<script lang="ts" setup>
  import CommonMixins from '@/mixins/common';
  import { reactive, UnwrapRef, ref } from 'vue';
  import { RegisterForm, signUpUser } from '@/apis/user';
  import { RuleObject } from 'ant-design-vue/es/form/interface';
  import { useI18n } from 'vue-i18n';

  const { t } = useI18n();

  interface propsAttr {
    isManager?: boolean;
  }

  // vue 3.5 响应式 props 解构（编译器宏，默认值一等公民）——替代 withDefaults
  const { isManager = false } = defineProps<propsAttr>();

  // 注册成功后通知父组件（登录页关弹窗 / 管理页刷新用户表），
  // 替代原全局 EventBus('closeState')
  const emit = defineEmits<{ registered: [] }>();

  const registerForm: UnwrapRef<RegisterForm> = reactive({
    username: '',
    password: '',
    confirm_password: '',
    email: '',
    real_name: '',
    department: '',
  });

  const { regExpPassword } = CommonMixins();

  let validPassword = async (_rule: RuleObject, value: string) => {
    const pPattern = /^.*(?=.{6,})(?=.*\d)(?=.*[A-Z])(?=.*[a-z]).*$/;
    if (!pPattern.test(value)) {
      return Promise.reject(t('user.form.valid.password'));
    }
    if (value !== registerForm.password && value !== '') {
      return Promise.reject(t('user.form.valid.valid'));
    } else {
      return Promise.resolve();
    }
  };

  const rules = {
    username: [
      { trigger: 'blur', message: t('user.form.valid.user'), required: true },
    ],
    password: [{ validator: regExpPassword, trigger: 'blur', required: true }],
    confirm_password: [
      {
        trigger: 'blur',
        message: t('user.form.valid.confirm'),
        required: true,
      },
      { required: true, validator: validPassword, trigger: 'blur' },
    ],
    real_name: [
      {
        trigger: 'blur',
        message: t('user.form.valid.real_name'),
        required: true,
      },
    ],
    department: [
      { trigger: 'blur', message: t('user.form.valid.dept'), required: true },
    ],
    email: [
      {
        type: 'email',
        message: t('user.form.valid.email'),
        trigger: 'blur',
        required: true,
      },
    ],
  };

  const formRef = ref();

  const registering = ref(false);
  const registered = async () => {
    if (registering.value) return;
    try {
      await formRef.value.validate();
    } catch {
      return;
    }
    registering.value = true;
    try {
      const { data } = await signUpUser(registerForm, isManager);
      if (data.code !== 1200) return;
      resetFields();
      emit('registered');
    } catch {
      // Request interceptor displays connection and session errors.
    } finally {
      registering.value = false;
    }
  };

  const resetFields = () => {
    formRef.value.resetFields();
  };

  defineExpose({
    registered,
    resetFields,
  });
</script>

<style scoped>
  /* 字段多、容器窄：行距 24px→10px、标签 12px，一行放下「标签 + 输入框」；
   标签宽度交给内容，长标签自动撑开，不会被输入框截断 */
  :deep(.ant-form-item) {
    margin-bottom: 10px;
  }
  :deep(.ant-form-item .ant-form-item-label) {
    font-size: 12px;
  }
</style>
