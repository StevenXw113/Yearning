<template>
  <a-modal
    open
    title="修改本地管理员密码"
    ok-text="保存并重新登录"
    cancel-text="取消"
    :confirm-loading="saving"
    :mask-closable="false"
    :closable="!saving"
    :cancel-button-props="{ disabled: saving }"
    @cancel="close"
    @ok="save"
  >
    <form class="password-fields" @submit.prevent="save">
      <a-alert v-if="error" type="error" show-icon :message="error" />
      <label for="current-password">当前密码</label>
      <a-input-password
        id="current-password"
        v-model:value="current"
        autocomplete="current-password"
      />
      <label for="new-password">新密码</label>
      <a-input-password
        id="new-password"
        v-model:value="next"
        autocomplete="new-password"
      />
      <a-typography-text type="secondary"
        >至少 15 个字符，最多 72 字节。保存后当前会话将失效。</a-typography-text
      >
      <label for="confirm-password">确认新密码</label>
      <a-input-password
        id="confirm-password"
        v-model:value="confirm"
        autocomplete="new-password"
        @press-enter="save"
      />
    </form>
  </a-modal>
</template>
<script setup lang="ts">
  import { ref } from 'vue';
  import { useRouter } from 'vue-router';
  import { changeLocalPassword } from '@/apis/loginApi';
  import { useUserStore } from '@/store';
  import { antdFeedback } from '@/config/antdApp';
  const router = useRouter();
  const store = useUserStore();
  const emit = defineEmits<{ close: [] }>();
  const current = ref(''),
    next = ref(''),
    confirm = ref(''),
    error = ref(''),
    saving = ref(false);
  function close() {
    if (!saving.value) emit('close');
  }
  async function save() {
    if (saving.value) return;
    if (!current.value) {
      error.value = '请输入当前密码。';
      return;
    }
    if (
      Array.from(next.value.trim()).length < 15 ||
      new TextEncoder().encode(next.value).length > 72
    ) {
      error.value = '新密码至少 15 个字符，最多 72 字节。';
      return;
    }
    if (next.value === current.value) {
      error.value = '新密码不能与当前密码相同。';
      return;
    }
    if (next.value !== confirm.value) {
      error.value = '两次输入的新密码不一致。';
      return;
    }
    saving.value = true;
    try {
      const { data } = await changeLocalPassword(current.value, next.value);
      if (data.code !== 1200) throw new Error();
    } catch (e) {
      const status = (e as { response?: { status: number } })?.response?.status;
      error.value =
        status === 429
          ? '尝试次数过多，请一分钟后重试。'
          : status === 403
            ? '当前密码不正确。'
            : '密码修改失败，请稍后重试。';
      current.value = '';
      return;
    } finally {
      saving.value = false;
    }
    store.clearSession();
    emit('close');
    antdFeedback.notification.success({
      message: '密码已更新，请使用新密码登录。',
    });
    await router.replace('/login');
  }
</script>
<style scoped>
  .password-fields {
    display: grid;
    gap: 8px;
    margin: 20px 0;
  }
  .password-fields label:not(:first-child) {
    margin-top: 8px;
  }
</style>
