<template>
  <div
    class="sql-file-drop-zone"
    @dragenter.capture="onDragEnter"
    @dragover.capture="onDragOver"
    @dragleave.capture="onDragLeave"
    @drop.capture="onDrop"
  >
    <a-upload
      v-if="showPicker"
      class="sql-file-picker"
      accept=".sql,.txt"
      :show-upload-list="false"
      :before-upload="selectFile"
    >
      <span class="sql-file-drop-hint"
        ><CloudUploadOutlined aria-hidden="true" /><span
          ><strong>{{ t('common.upload.label') }}</strong
          ><span>{{ t('common.upload.description') }}</span></span
        ><small>{{ t('common.upload.formats') }}</small></span
      >
    </a-upload>
    <slot :select-file="selectFile" />
    <div v-if="dragDepth > 0" class="sql-file-drop-overlay" role="status">
      {{ t('order.apply.upload.drop') }}
    </div>
  </div>
</template>

<script setup lang="ts">
  import { ref } from 'vue';
  import { App } from 'ant-design-vue';
  import { CloudUploadOutlined } from '@ant-design/icons-vue';
  import { useI18n } from 'vue-i18n';

  withDefaults(defineProps<{ showPicker?: boolean }>(), { showPicker: true });
  const emit = defineEmits<{ file: [file: File] }>();
  const { message } = App.useApp();
  const { t } = useI18n();
  const dragDepth = ref(0);
  const selectFile = (file: File) => {
    emit('file', file);
    return false;
  };
  const hasFiles = (event: DragEvent) =>
    Array.from(event.dataTransfer?.types ?? []).includes('Files');

  const onDragEnter = (event: DragEvent) => {
    if (!hasFiles(event)) return;
    event.preventDefault();
    event.stopPropagation();
    dragDepth.value++;
  };

  const onDragOver = (event: DragEvent) => {
    if (!hasFiles(event)) return;
    // Capture before Monaco handles the drop or the browser opens the file.
    event.preventDefault();
    event.stopPropagation();
    if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy';
  };

  const onDragLeave = (event: DragEvent) => {
    if (dragDepth.value === 0) return;
    event.preventDefault();
    event.stopPropagation();
    dragDepth.value = Math.max(0, dragDepth.value - 1);
  };

  const onDrop = (event: DragEvent) => {
    dragDepth.value = 0;
    if (!hasFiles(event)) return;
    event.preventDefault();
    event.stopPropagation();
    const files = Array.from(event.dataTransfer?.files ?? []);
    if (files.length !== 1) {
      message.warning(t('order.apply.upload.single'));
      return;
    }
    emit('file', files[0]);
  };
</script>

<style scoped>
  .sql-file-picker {
    display: block;
    margin-bottom: 20px;
  }
  .sql-file-picker :deep(.ant-upload) {
    display: block;
    width: 100%;
  }
  .sql-file-drop-hint {
    display: flex;
    align-items: center;
    gap: 14px;
    width: 100%;
    padding: 16px 20px;
    text-align: left;
    border: 1px dashed var(--ui-border);
    border-radius: 10px;
    background: var(--ui-surface);
    color: var(--ui-text);
    font: inherit;
    transition:
      border-color 160ms ease,
      background-color 160ms ease;
  }
  .sql-file-drop-hint:hover {
    border-color: var(--ui-focus);
    background: var(--ui-accent-soft);
  }
  .sql-file-drop-hint > .anticon {
    display: grid;
    place-items: center;
    width: 40px;
    height: 40px;
    flex-shrink: 0;
    border-radius: 8px;
    color: var(--ui-focus);
    background: var(--ui-accent-soft);
    font-size: 22px;
  }
  .sql-file-drop-hint strong {
    display: block;
    font-size: 13px;
    font-weight: 600;
  }
  .sql-file-drop-hint span span {
    display: block;
    color: var(--ui-text-muted);
    font-size: 12px;
    margin-top: 3px;
  }
  .sql-file-drop-hint small {
    margin-left: auto;
    color: var(--ui-text-muted);
    font-size: 12px;
  }
  @media (max-width: 767px) {
    .sql-file-drop-hint {
      padding: 14px;
      flex-wrap: wrap;
    }
    .sql-file-drop-hint small {
      width: 100%;
      margin-left: 54px;
    }
  }

  .sql-file-drop-zone {
    position: relative;
  }

  .sql-file-drop-overlay {
    position: absolute;
    inset: 0;
    z-index: 10;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    border: 2px dashed var(--ui-focus);
    border-radius: 8px;
    background: var(--ui-surface);
    color: var(--ui-focus);
    font-size: 18px;
    text-align: center;
    pointer-events: none;
  }
</style>
