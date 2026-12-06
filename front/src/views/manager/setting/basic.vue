<template>
  <a-row>
    <a-col :xs="24" :lg="16" :xl="12">
      <a-divider orientation="left">{{ $t('setting.message.push') }}</a-divider>
      <a-form>
        <a-form-item :label="$t('setting.message.hook.addr')">
          <a-input v-model:value="config.message.web_hook"></a-input>
        </a-form-item>
        <a-form-item :label="$t('setting.message.hook.key')">
          <a-input-password
            v-model:value="config.message.key"
          ></a-input-password>
        </a-form-item>
        <a-form-item :label="$t('setting.message.smtp')">
          <a-input v-model:value="config.message.host"></a-input>
        </a-form-item>
        <a-form-item :label="$t('setting.message.smtp.enabled')">
          <a-checkbox v-model:checked="config.message.ssl"></a-checkbox>
        </a-form-item>
        <a-form-item :label="$t('setting.message.smtp.port')">
          <a-input-number v-model:value="config.message.port"></a-input-number>
        </a-form-item>
        <a-form-item :label="$t('setting.message.smtp.user')">
          <a-input v-model:value="config.message.user"></a-input>
        </a-form-item>
        <a-form-item :label="$t('setting.message.smtp.password')">
          <a-input-password
            v-model:value="config.message.password"
          ></a-input-password>
        </a-form-item>
        <a-form-item :label="$t('setting.message.smtp.test')">
          <a-input v-model:value="config.message.to_user"></a-input>
        </a-form-item>
        <a-form-item :label="$t('setting.message.mail.switch')">
          <a-switch v-model:checked="config.message.mail"></a-switch>
        </a-form-item>
        <a-form-item :label="$t('setting.message.hook.switch')">
          <a-switch v-model:checked="config.message.ding"></a-switch>
        </a-form-item>
        <a-form-item>
          <a-space>
            <a-button type="primary" @click="testMessageHook('ding', config)">{{
              $t('setting.message.action.hook')
            }}</a-button>
            <a-button
              type="primary"
              ghost
              @click="testMessageHook('mail', config)"
              >{{ $t('setting.message.action.mail') }}</a-button
            >
          </a-space>
        </a-form-item>
      </a-form>
    </a-col>
  </a-row>
  <div class="settings-actions"><Btn /></div>
</template>

<script setup lang="ts">
  import Btn from './btn.vue';
  import { testMessageHook, Settings } from '@/apis/setting';
  import { inject } from 'vue';
  const config = inject('config') as Settings;
</script>

<style scoped>
  /* 设置项标签偏长且长短不一：12px 字号 + 行距 10px，标签最小 8.5em 让各行的控件左对齐，
   更长的标签（英文/长中文）自动撑开，不会被输入框截断 */
  :deep(.ant-form-item) {
    margin-bottom: 10px;
  }
  :deep(.ant-form-item .ant-form-item-label) {
    min-width: 8.5em;
    font-size: 12px;
  }
</style>
