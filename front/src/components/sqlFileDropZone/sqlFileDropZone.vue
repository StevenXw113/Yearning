<template>
  <div
    class="sql-file-drop-zone"
    @dragenter.capture="onDragEnter"
    @dragover.capture="onDragOver"
    @dragleave.capture="onDragLeave"
    @drop.capture="onDrop"
  >
    <slot />
    <div v-if="dragDepth > 0" class="sql-file-drop-overlay" role="status">
      {{ t('order.apply.upload.drop') }}
    </div>
  </div>
</template>

<script setup lang="ts">
  import { ref } from 'vue';
  import { App } from 'ant-design-vue';
  import { useI18n } from 'vue-i18n';

  const emit = defineEmits<{ file: [file: File] }>();
  const { message } = App.useApp();
  const { t } = useI18n();
  const dragDepth = ref(0);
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
    border: 2px dashed var(--ant-color-primary, #1677ff);
    border-radius: 8px;
    background: var(--ant-color-bg-container, #fff);
    color: var(--ant-color-primary, #1677ff);
    font-size: 18px;
    text-align: center;
    pointer-events: none;
  }
</style>
