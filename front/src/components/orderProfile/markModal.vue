<template>
  <a-modal
    v-model:open="is_open"
    :title="$t('order.mark.title')"
    :confirm-loading="confirmLoading"
    @ok="postMark"
  >
    <a-textarea
      :aria-label="$t('order.mark.tips')"
      v-model:value="content"
      :rows="5"
      :placeholder="$t('order.mark.placeholder')"
    ></a-textarea>
  </a-modal>
</template>

<script lang="ts" setup>
  import { markOrderFinished } from '@/apis/orderPostApis';
  import CommonMixins from '@/mixins/common';
  import { App } from 'ant-design-vue';
  const { message } = App.useApp();
  import { ref } from 'vue';
  import { useI18n } from 'vue-i18n';

  const emit = defineEmits(['close']);

  const props = defineProps<{
    workId: string;
    sqlRevision?: number;
  }>();

  const { t } = useI18n();

  const content = ref('');

  const confirmLoading = ref(false);

  // 手动标记完成必须填写处理说明，便于审计追溯（后端同样强校验）
  const postMark = async () => {
    if (!content.value.trim()) {
      message.warning(t('order.mark.placeholder'));
      return;
    }
    confirmLoading.value = true;
    const { data } = await markOrderFinished(
      props.workId,
      content.value,
      expectedRevision.value,
    );
    confirmLoading.value = false;
    if (data.code === 1200) {
      message.success(data.text);
      turnState();
      emit('close');
    }
  };

  const { is_open, turnState: toggleState } = CommonMixins();
  const expectedRevision = ref<number>();
  const turnState = () => {
    if (!is_open.value) expectedRevision.value = props.sqlRevision;
    toggleState();
  };

  defineExpose({
    turnState,
  });
</script>
