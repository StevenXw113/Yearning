<template>
  <div
    v-if="engine && (!compact || choices.length)"
    :class="{ 'change-tools': !compact }"
  >
    <a-space wrap
      ><a-dropdown v-if="choices.length" :trigger="['click']"
        ><a-button :size="compact ? 'middle' : 'small'"
          >{{ t('order.form.templates') }} <DownOutlined /></a-button
        ><template #overlay
          ><a-menu
            ><a-menu-item
              v-for="[label, sql] in choices"
              :key="label"
              @click="useTemplate(sql)"
              >{{ label }}</a-menu-item
            ></a-menu
          ></template
        ></a-dropdown
      >
      <span v-if="!compact"
        >{{ t('order.form.recovery') }} ·
        {{ recoveryAdvice(engine.db_type, type) }}</span
      ></a-space
    >
  </div>
</template>
<script setup lang="ts">
  import { DownOutlined } from '@ant-design/icons-vue';
  import { useI18n } from 'vue-i18n';
  import { computed } from 'vue';
  import { App } from 'ant-design-vue';
  import type { EngineDescriptor } from '@/apis/engines';
  import { templates, recoveryAdvice } from '@/lib/changeTools';
  const props = defineProps<{
    compact?: boolean;
    engine?: EngineDescriptor;
    access?: string;
    type?: number;
    editor?: {
      GetValue: () => string;
      ChangeEditorText: (sql: string) => void;
    };
  }>();
  const { t } = useI18n();
  const emit = defineEmits(['replace']);
  const { modal } = App.useApp();
  const choices = computed(() =>
    templates(props.engine?.kind || '', props.access),
  );
  const useTemplate = (sql: string) => {
    const { editor, engine } = props;
    if (!editor) return;
    const before = editor.GetValue();
    const apply = () => {
      if (
        editor === props.editor &&
        engine === props.engine &&
        before === editor.GetValue()
      ) {
        editor.ChangeEditorText(sql);
        emit('replace');
      }
    };
    if (!before.trim()) apply();
    else
      modal.confirm({
        title: t('order.form.useTemplate'),
        content: t('order.form.templateHint'),
        onOk: apply,
      });
  };
</script>
<style scoped>
  .change-tools {
    margin: 8px 0;
    color: var(--ui-text-muted);
    font-size: 13px;
    line-height: 1.6;
  }
</style>
