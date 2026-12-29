<template>
  <div class="channel">
    <h3>Webhook</h3>
    <a-switch
      v-model:checked="message.ding"
      :aria-label="t('setting.message.hook.switch')"
    />
    <a-button
      :loading="testing === 'ding'"
      :disabled="!!testing"
      @click="test('ding')"
      >{{ t('setting.message.action.hook') }}</a-button
    >
  </div>
  <div class="form-grid">
    <a-form-item :label="t('setting.message.hook.addr')" name="web_hook">
      <a-input v-model:value="message.web_hook" placeholder="https://" />
    </a-form-item>
    <a-form-item :label="t('setting.message.hook.key')" name="key">
      <a-input-password
        v-model:value="message.key"
        autocomplete="new-password"
        :placeholder="t('setting.keepSecret')"
      />
    </a-form-item>
  </div>
  <div class="channel mail">
    <h3>{{ t('setting.mail') }}</h3>
    <a-switch
      v-model:checked="message.mail"
      :aria-label="t('setting.message.mail.switch')"
    />
    <a-button
      :loading="testing === 'mail'"
      :disabled="!!testing"
      @click="test('mail')"
      >{{ t('setting.message.action.mail') }}</a-button
    >
  </div>
  <div class="form-grid">
    <a-form-item :label="t('setting.message.smtp')" name="host"
      ><a-input v-model:value="message.host"
    /></a-form-item>
    <div class="port">
      <a-form-item :label="t('setting.message.smtp.port')" name="port">
        <a-input-number
          v-model:value="message.port"
          :precision="0"
          :min="1"
          :max="65535"
        />
      </a-form-item>
      <a-checkbox v-model:checked="message.ssl">{{
        t('setting.message.smtp.enabled')
      }}</a-checkbox>
    </div>
    <a-form-item :label="t('setting.message.smtp.user')" name="user"
      ><a-input v-model:value="message.user" autocomplete="off"
    /></a-form-item>
    <a-form-item :label="t('setting.message.smtp.password')" name="password">
      <a-input-password
        v-model:value="message.password"
        autocomplete="new-password"
        :placeholder="t('setting.keepSecret')"
      />
    </a-form-item>
    <a-form-item :label="t('setting.message.smtp.test')" name="to_user"
      ><a-input v-model:value="message.to_user" type="email"
    /></a-form-item>
  </div>
</template>
<script setup lang="ts">
  import { ref } from 'vue';
  import { useI18n } from 'vue-i18n';
  import { testMessageHook, type Message } from '@/apis/setting';
  const message = defineModel<Message>({ required: true });
  const { t } = useI18n();
  const testing = ref('');
  async function test(type: 'ding' | 'mail') {
    if (testing.value) return;
    testing.value = type;
    try {
      await testMessageHook(type, { message: message.value });
    } catch {
      /* Global request feedback. */
    } finally {
      testing.value = '';
    }
  }
</script>
<style scoped>
  .channel {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
    margin-bottom: 12px;
  }
  @container editor (max-width: 340px) {
    .channel {
      gap: 8px;
    }
    .channel .ant-btn {
      padding-inline: 9px;
    }
  }
  .channel.mail {
    margin-top: 8px;
  }
  .channel h3 {
    margin: 0;
    font-weight: 600;
    font-size: 15px;
    color: var(--ui-text);
  }
  .channel .ant-btn {
    margin-inline-start: auto;
  }
  .port {
    display: flex;
    align-items: flex-end;
    gap: 16px;
  }
  .port .ant-form-item {
    flex: 1;
  }
  .port .ant-input-number {
    width: 100%;
  }
  .port .ant-checkbox-wrapper {
    margin-bottom: 23px;
  }
</style>
