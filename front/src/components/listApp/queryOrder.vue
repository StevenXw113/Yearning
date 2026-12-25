<template>
  <a-row type="flex" justify="start" align="middle">
    <a-col :xs="24" :md="16" :xl="12">
      <a-form layout="vertical">
        <a-form-item :label="$t('order.query.audit.source')">
          <a-select
            v-model:value="form.source_id"
            show-search
            :filter-option="filterOption"
            @select="
              (_e: string, a: any) =>
                (form.text = t('common.table.source') + `:${a.key}\n`)
            "
          >
            <a-select-option
              v-for="i in options"
              :key="i.source"
              :value="i.source_id"
              >{{ i.source }}</a-select-option
            >
          </a-select>
        </a-form-item>
        <a-form-item v-if="isExport" :label="$t('order.query.audit.export')">
          <a-radio-group v-model:value="form.export" name="radioGroup">
            <a-radio :value="0">{{ $t('common.no') }}</a-radio>
            <a-radio :value="1">{{ $t('common.yes') }}</a-radio>
          </a-radio-group>
        </a-form-item>
        <a-form-item :label="$t('order.query.audit.remark')" required>
          <a-textarea v-model:value="form.text" :rows="5"></a-textarea>
        </a-form-item>
        <a-form-item>
          <a-button
            block
            :disabled="!form.source_id || !form.text.trim()"
            @click="postQuery"
            >{{ $t('common.commit') }}
          </a-button>
        </a-form-item>
      </a-form>
    </a-col>
  </a-row>
</template>

<script lang="ts" setup>
  import { QueryPost, queryPostOrder } from '@/apis/query';
  import { reactive } from 'vue';
  import { useI18n } from 'vue-i18n';
  import type { ISource } from '@/apis/source';
  import { useDebounceFn } from '@vueuse/core';

  defineProps<{
    isExport: boolean;
    options: ISource[];
  }>();

  const form = reactive<QueryPost>({
    source_id: '',
    text: '',
    export: 0,
  });

  const { t } = useI18n();

  const filterOption = (input: string, option: any) => {
    return option.key.toLowerCase().indexOf(input.toLowerCase()) >= 0;
  };

  const postQuery = useDebounceFn(() => {
    queryPostOrder(form);
  }, 200);
</script>
