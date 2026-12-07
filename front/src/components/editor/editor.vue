<template>
  <div :id="props.containerId" :style="{ height: `${editorHeight}px` }"></div>
  <div
    class="editor-resize-handle"
    role="separator"
    tabindex="0"
    aria-orientation="horizontal"
    :aria-controls="props.containerId"
    :aria-label="t('query.editor.resize')"
    :aria-valuemin="MIN_HEIGHT"
    :aria-valuemax="MAX_HEIGHT"
    :aria-valuenow="editorHeight"
    :title="t('query.editor.resize.tips')"
    @pointerdown="startResize"
    @pointermove="resize"
    @pointerup="stopResize"
    @pointercancel="stopResize"
    @lostpointercapture="stopResize"
    @keydown="resizeWithKeyboard"
    @dblclick="editorHeight = DEFAULT_HEIGHT"
  >
    <span aria-hidden="true" class="editor-grip"></span>
  </div>
  <div class="editor-actions">
    <a-button
      type="primary"
      :title="isAdvisor ? t('common.editor.adv') : t('common.editor.tips')"
      @click="btnGetValue"
      >{{ getValBtnName }}</a-button
    >
    <a-button v-if="props.isAdvisor" @click="btnGenSQL">{{
      $t('query.editor.text2sql')
    }}</a-button>
    <a-button @click="btnSetValue">{{ $t('query.editor.beauty') }}</a-button>
    <slot name="actions" />
  </div>
</template>

<script setup lang="ts">
  import * as monaco from 'monaco-editor';
  // monaco 0.5x 的 exports 映射（./* → ./esm/vs/*.js）下,worker 子路径需从包根重写
  import editorWorker from 'monaco-editor/editor/editor.worker?worker';
  import { onMounted, onUnmounted, ref } from 'vue';
  import { theme } from 'ant-design-vue';
  import { format } from 'sql-formatter';
  // sql-formatter v15 起 format 需显式方言；项目以 MySQL 方言为主
  // （Doris 兼容 MySQL 语法；pg 侧美化细节略有出入可接受）
  import { mergeDDLSTMT } from '@/apis/orderPostApis';
  import { useI18n } from 'vue-i18n';

  self.MonacoEnvironment = {
    getWorker() {
      return new editorWorker();
    },
  };

  interface Props {
    containerId?: string;
    readonly?: boolean;
    isQuery?: boolean;
    isAdvisor?: boolean;
  }

  const props = withDefaults(defineProps<Props>(), {
    containerId: '',
    readonly: false,
    isQuery: false,
  });

  const { t } = useI18n();

  const getValBtnName = props.isQuery
    ? t('query.editor.query')
    : props.isAdvisor
      ? t('query.editor.advisor')
      : t('query.editor.test');

  const emit = defineEmits(['getValues', 'changeContent', 'getSQLGen']);

  let model = {} as monaco.editor.IStandaloneCodeEditor;

  const btnGetValue = () => {
    const sel = emitSelectedOrAllValues(model);
    sel !== '' ? emit('getValues', sel) : emit('getValues', model.getValue());
  };

  const btnGenSQL = () => {
    const sel = emitSelectedOrAllValues(model);
    sel !== '' ? emit('getSQLGen', sel) : emit('getSQLGen', model.getValue());
  };

  const btnSetValue = () => {
    setEditorValue(model);
  };

  const setEditorValue = (ed: monaco.editor.ICodeEditor) => {
    ed.setValue(format(ed.getValue(), { language: 'mysql' }));
  };

  const emitSelectedOrAllValues = (ed: monaco.editor.ICodeEditor) => {
    let s = ed.getModel() as monaco.editor.ITextModel;
    let sel = s.getValueInRange(ed.getSelection() as monaco.Selection);
    return sel;
  };

  const beautyFunc: monaco.editor.IActionDescriptor = {
    id: 'ms-beauty',
    label: t('query.editor.beauty'),
    keybindings: [monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyB],
    contextMenuGroupId: 'navigation',
    contextMenuOrder: 1.5,
    run: function (ed: monaco.editor.ICodeEditor) {
      setEditorValue(ed);
    },
  };

  const mergeDDL: monaco.editor.IActionDescriptor = {
    id: 'ms-merge',
    label: t('query.editor.merge'),
    keybindings: [monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyM],
    contextMenuGroupId: 'navigation',
    contextMenuOrder: 1.5,
    run: async function (ed: monaco.editor.ICodeEditor) {
      let s = ed.getModel() as monaco.editor.ITextModel;
      let sel = s.getValueInRange(ed.getSelection() as monaco.Selection);
      let sqls: string;
      if (sel !== '') {
        sqls = sel;
      } else {
        sqls = ed.getValue();
      }
      const { data } = await mergeDDLSTMT(sqls);
      ed.setValue(data.payload);
    },
  };

  const GetValueFunc: monaco.editor.IActionDescriptor = {
    id: 'ms-test',
    label: getValBtnName,
    keybindings: [monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyE],
    contextMenuGroupId: 'navigation',
    contextMenuOrder: 1.5,
    run: function () {
      btnGetValue();
    },
  };

  const GetSQLGenFunc: monaco.editor.IActionDescriptor = {
    id: 'ms-gen',
    label: t('query.editor.text2sql'),
    keybindings: [monaco.KeyMod.CtrlCmd | monaco.KeyCode.Digit1],
    contextMenuGroupId: 'navigation',
    contextMenuOrder: 1.5,
    run: function () {
      btnGenSQL();
    },
  };

  const ChangeEditorText = (sql: string) => {
    model.setValue(sql);
  };

  const GetValue = () => {
    return model.getValue();
  };

  const { token } = theme.useToken();
  const MIN_HEIGHT = 200;
  const MAX_HEIGHT = 1200;
  const DEFAULT_HEIGHT = 250;
  const editorHeight = ref(DEFAULT_HEIGHT);
  let drag: { pointerId: number; y: number; height: number } | undefined;

  const setHeight = (height: number) => {
    editorHeight.value = Math.round(
      Math.min(MAX_HEIGHT, Math.max(MIN_HEIGHT, height)),
    );
  };

  const startResize = (event: PointerEvent) => {
    if (event.button !== 0 || drag) return;
    const handle = event.currentTarget as HTMLElement;
    handle.setPointerCapture(event.pointerId);
    handle.focus({ preventScroll: true });
    drag = {
      pointerId: event.pointerId,
      y: event.clientY,
      height: editorHeight.value,
    };
    event.preventDefault();
  };

  const resize = (event: PointerEvent) => {
    if (drag?.pointerId === event.pointerId) {
      setHeight(drag.height + event.clientY - drag.y);
    }
  };

  const stopResize = (event: PointerEvent) => {
    if (drag?.pointerId === event.pointerId) drag = undefined;
  };

  const resizeWithKeyboard = (event: KeyboardEvent) => {
    switch (event.key) {
      case 'ArrowUp':
        setHeight(editorHeight.value - 40);
        break;
      case 'ArrowDown':
        setHeight(editorHeight.value + 40);
        break;
      case 'Home':
        setHeight(MIN_HEIGHT);
        break;
      case 'End':
        setHeight(MAX_HEIGHT);
        break;
      case 'Enter':
        setHeight(DEFAULT_HEIGHT);
        break;
      default:
        return;
    }
    event.preventDefault();
  };

  onMounted(() => {
    model = monaco.editor.create(
      document.getElementById(props.containerId) as HTMLElement,
      {
        language: 'sql',
        fontSize: 16,
        theme:
          localStorage.getItem('theme') === 'light' ? 'vs-light' : 'vs-dark',
        automaticLayout: true,
        readOnly: props.readonly,
        accessibilityHelpUrl: 'https://next.yearning.io',
      },
    );
    // Add a valid expression here
    model.addAction(GetValueFunc);
    props.isQuery ? null : model.addAction(mergeDDL);
    props.isAdvisor ? model.addAction(GetSQLGenFunc) : null;

    model.addAction(beautyFunc);
    model.focus();
    model.onDidChangeModelContent(() => {
      emit('changeContent');
    });
  });

  onUnmounted(() => {
    model.dispose();
  });

  defineExpose({
    ChangeEditorText,
    GetValue,
  });
</script>

<style scoped>
  .editor-resize-handle {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    min-height: 28px;
    color: v-bind('token.colorTextSecondary');
    background: v-bind('token.colorFillQuaternary');
    border-top: 1px solid v-bind('token.colorBorderSecondary');
    cursor: ns-resize;
    user-select: none;
    touch-action: none;
    font-size: 12px;
  }

  .editor-resize-handle:hover,
  .editor-resize-handle:focus-visible {
    color: v-bind('token.colorPrimary');
    background: v-bind('token.colorPrimaryBg');
  }

  .editor-resize-handle:focus-visible {
    outline: 2px solid v-bind('token.colorPrimary');
    outline-offset: -2px;
  }

  @media (pointer: coarse) {
    .editor-resize-handle {
      min-height: 44px;
    }
  }
  .editor-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    padding: 12px;
  }
  .editor-grip {
    width: 32px;
    height: 4px;
    border-radius: 2px;
    background: currentColor;
    opacity: 0.5;
  }
</style>
