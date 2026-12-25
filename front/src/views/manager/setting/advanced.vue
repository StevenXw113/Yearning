<template>
  <a-row :gutter="[32, 24]">
    <a-col :xs="24" :xl="11">
      <a-form>
        <a-form-item :label="$t('setting.adv.query.limit')">
          <a-input-number
            v-model:value="config.other.limit"
            :min="1"
          ></a-input-number>
        </a-form-item>
        <a-form-item :label="$t('setting.adv.env')">
          <template v-for="item in config.other.idc" :key="item">
            <a-tag color="#B38D57" closable @close="closeTag(item)">{{
              item
            }}</a-tag>
          </template>

          <a-space class="settings-tag-input">
            <a-input
              v-model:value="config.other.force"
              :placeholder="$t('setting.adv.env.tips')"
            ></a-input>
            <a-button @click="pushEnv">{{
              $t('setting.adv.env.add')
            }}</a-button>
          </a-space>
        </a-form-item>
        <template v-if="config.other.risk_policy">
          <a-form-item :label="$t('order.risk.thresholds')">
            <a-space wrap>
              <a-input-number
                v-model:value="config.other.risk_policy.high"
                :addon-before="$t('order.risk.3')"
                :min="1"
                :max="config.other.risk_policy.critical - 1"
                :precision="0"
              />
              <a-input-number
                v-model:value="config.other.risk_policy.critical"
                :addon-before="$t('order.risk.4')"
                :min="config.other.risk_policy.high + 1"
                :max="1000000000"
                :precision="0"
              />
            </a-space>
          </a-form-item>
          <a-form-item
            :label="$t('order.risk.dbaFrom')"
            :extra="$t('order.risk.configHelp')"
          >
            <a-select
              v-model:value="config.other.risk_policy.dba_from"
              style="width: 150px"
              ><a-select-option v-for="n in [2, 3, 4]" :key="n" :value="n">{{
                $t(`order.risk.${n}`)
              }}</a-select-option></a-select
            >
          </a-form-item>
        </template>
        <a-form-item :label="$t('setting.adv.production.tags')">
          <template
            v-for="item in config.other.production_audit_tags"
            :key="item"
          >
            <a-tag color="#CF1322" closable @close="closeProductionTag(item)">{{
              item
            }}</a-tag>
          </template>

          <a-space class="settings-tag-input">
            <a-input
              v-model:value="productionTagInput"
              :placeholder="$t('setting.adv.production.tags.tips')"
              @press-enter="pushProductionTag"
            ></a-input>
            <a-button @click="pushProductionTag">{{
              $t('setting.adv.production.tags.add')
            }}</a-button>
          </a-space>
          <div style="color: #8c8c8c; font-size: 12px; margin-top: 4px">
            {{ $t('setting.adv.production.tags.help') }}
          </div>
        </a-form-item>
        <a-form-item :label="$t('setting.adv.query.open')">
          <a-switch v-model:checked="config.other.query"></a-switch>
        </a-form-item>

        <a-form-item :label="$t('setting.adv.query.export')">
          <a-radio-group v-model:value="config.other.export" name="radioGroup">
            <a-radio :value="false">{{ $t('common.no') }}</a-radio>
            <a-radio :value="true">{{ $t('common.yes') }}</a-radio>
          </a-radio-group>
        </a-form-item>
        <a-form-item
          :label="$t('setting.adv.order.manual')"
          :tooltip="$t('setting.adv.order.manual.tips')"
        >
          <a-switch v-model:checked="config.other.manual_execute"></a-switch>
        </a-form-item>
        <a-form-item :label="$t('setting.adv.query.expire')">
          <a-input-number v-model:value="config.other.ex_query_time" :min="1">
          </a-input-number>
          {{ $t('setting.adv.query.mins') }}
        </a-form-item>
        <a-form-item :label="$t('setting.adv.domain')">
          <a-input v-model:value="config.other.domain" />
        </a-form-item>
      </a-form>
    </a-col>
    <a-col :xs="24" :xl="13">
      <a-divider orientation="left">{{ $t('setting.data.clear') }}</a-divider>
      <a-form>
        <a-form-item :label="$t('setting.data.clear.order')">
          <a-space>
            <a-range-picker
              v-model:value="config.other.overdue"
              show-time
              format="YYYY/MM/DD HH:mm"
              :presets="dateRanges"
            />
            <a-popconfirm
              :title="$t('setting.data.clear.tips')"
              @confirm="clearOrder"
            >
              <a-button>{{ $t('common.delete') }}</a-button>
            </a-popconfirm>
          </a-space>
        </a-form-item>
        <a-form-item :label="$t('setting.data.clear.query')">
          <a-space>
            <a-range-picker
              v-model:value="config.other.query_expire"
              show-time
              format="YYYY/MM/DD HH:mm"
              :presets="dateRanges"
            />
            <a-popconfirm
              :title="$t('setting.data.clear.tips')"
              @confirm="clearQuery"
            >
              <a-button>{{ $t('common.delete') }}</a-button>
            </a-popconfirm>
          </a-space>
        </a-form-item>
      </a-form>
    </a-col>
  </a-row>
  <div class="settings-actions"><Btn /></div>
</template>

<script setup lang="ts">
  import Btn from './btn.vue';
  import { Settings, deleteOrderRecords } from '@/apis/setting';
  import { inject, ref } from 'vue';
  import dayjs from 'dayjs';

  const config = ref(inject('config') as Settings);

  const clearQuery = async () => {
    if (config.value.other.query_expire !== undefined) {
      await deleteOrderRecords({
        date: config.value.other.query_expire.map((item) =>
          item.format('YYYY-MM-DD HH:mm'),
        ),
        tp: true,
      });
    }
  };

  const dateRanges =
    sessionStorage.getItem('lang') === 'en_US'
      ? [
          {
            label: 'this month',
            value: [dayjs().startOf('month'), dayjs().endOf('month')],
          },
        ]
      : [
          {
            label: '本月',
            value: [dayjs().startOf('month'), dayjs().endOf('month')],
          },
        ];

  const pushEnv = () => {
    const value = config.value.other.force.trim();
    if (!value) return;
    if (
      !config.value.other.idc.some(
        (i) => i.toLowerCase() === value.toLowerCase(),
      )
    ) {
      config.value.other.idc.push(value);
    }
    config.value.other.force = '';
  };

  const productionTagInput = ref('');

  const pushProductionTag = () => {
    const value = productionTagInput.value.trim();
    if (!value) return;
    const tags = config.value.other.production_audit_tags || [];
    if (!tags.some((i) => i.toLowerCase() === value.toLowerCase())) {
      tags.push(value);
    }
    config.value.other.production_audit_tags = tags;
    productionTagInput.value = '';
  };

  const closeProductionTag = (removedTag: string) => {
    config.value.other.production_audit_tags = (
      config.value.other.production_audit_tags || []
    ).filter((tag) => tag !== removedTag);
  };

  const clearOrder = async () => {
    if (config.value.other.overdue !== undefined) {
      await deleteOrderRecords({
        date: config.value.other.overdue.map((item) =>
          item.format('YYYY-MM-DD HH:mm'),
        ),
        tp: false,
      });
    }
  };

  const closeTag = (removedTag: string) => {
    const tags = config.value.other.idc.filter((tag) => tag !== removedTag);
    config.value.other.idc = tags;
  };
</script>

<style scoped>
  /* 设置项标签偏长且长短不一：12px 字号 + 行距 10px，标签最小 8.5em 让各行的控件左对齐，
   更长的标签自动撑开，不会被输入框截断 */
  :deep(.ant-form-item) {
    margin-bottom: 10px;
  }
  :deep(.ant-form-item .ant-form-item-label) {
    min-width: 8.5em;
    font-size: 12px;
  }
</style>
