<template>
  <div class="channel">
    <h3>Webhook</h3>
    <a-switch
      v-model:checked="message.ding"
      :aria-label="t('setting.message.hook.switch')"
    />
    <div class="channel-actions">
      <a-button
        v-for="mode in modes"
        :key="mode"
        :aria-label="'Webhook' + ' · ' + t('setting.test.' + mode)"
        :loading="testing === 'ding' + mode"
        :disabled="busy || !canTest('ding', mode)"
        @click="test('ding', mode)"
        >{{ t('setting.test.' + mode) }}</a-button
      >
    </div>
  </div>
  <a-alert
    v-if="result?.channel === 'ding'"
    :type="result.type"
    :message="result.text"
    show-icon
    role="status"
  />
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
    <div class="channel-actions">
      <a-button
        v-for="mode in modes"
        :key="mode"
        :aria-label="t('setting.mail') + ' · ' + t('setting.test.' + mode)"
        :loading="testing === 'mail' + mode"
        :disabled="busy || !canTest('mail', mode)"
        @click="test('mail', mode)"
        >{{ t('setting.test.' + mode) }}</a-button
      >
    </div>
  </div>
  <a-alert
    v-if="result?.channel === 'mail'"
    :type="result.type"
    :message="result.text"
    show-icon
    role="status"
  />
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
  import { ref, watch } from 'vue';
  import { useI18n } from 'vue-i18n';
  import {
    testMessageHook,
    type Message,
    type NotificationChannel,
    type NotificationMode,
  } from '@/apis/setting';
  const props = defineProps<{ saved: Message; busy: boolean }>();
  const emit = defineEmits<{ testing: [value: boolean] }>();
  const message = defineModel<Message>({ required: true });
  const { t } = useI18n();
  const modes = ['saved', 'draft'] as const;
  const testing = ref('');
  const result = ref<{
    channel: NotificationChannel;
    type: 'success' | 'info' | 'error';
    text: string;
  }>();
  watch([message, () => props.saved], () => (result.value = undefined), {
    deep: true,
  });
  function fields(channel: NotificationChannel, config: Message) {
    const { web_hook, key, host, port, ssl, user, password, to_user } = config;
    return channel === 'ding'
      ? { web_hook, key }
      : { host, port, ssl, user, password, to_user };
  }
  function canTest(channel: NotificationChannel, mode: NotificationMode) {
    const saved = props.saved;
    if (mode === 'saved') {
      return channel === 'ding'
        ? !!saved.web_hook
        : !!(saved.host && saved.user && saved.to_user);
    }
    return (
      JSON.stringify(fields(channel, message.value)) !==
      JSON.stringify(fields(channel, saved))
    );
  }
  async function test(channel: NotificationChannel, mode: NotificationMode) {
    if (props.busy || testing.value || !canTest(channel, mode)) return;
    testing.value = channel + mode;
    emit('testing', true);
    result.value = undefined;
    const label = t('setting.test.' + mode);
    try {
      const { data } = await testMessageHook(
        channel,
        mode === 'saved'
          ? { mode }
          : { mode, message: fields(channel, message.value) },
      );
      const state = data.code === 1200 ? data.payload?.state : undefined;
      result.value = {
        channel,
        type:
          state === 'accepted'
            ? 'success'
            : state === 'queued'
              ? 'info'
              : 'error',
        text: `${label} · ${data.text || t('setting.test.failed')}`,
      };
    } catch {
      result.value = {
        channel,
        type: 'error',
        text: `${label} · ${t('setting.test.failed')}`,
      };
    } finally {
      testing.value = '';
      emit('testing', false);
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
  .channel-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-inline-start: auto;
  }
  .ant-alert {
    margin-bottom: 12px;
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
