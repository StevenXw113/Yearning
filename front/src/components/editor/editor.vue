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
      :type="props.reviewSecondary ? 'default' : 'primary'"
      :title="t('common.editor.tips')"
      @click="btnGetValue"
      >{{ getValBtnName }}</a-button
    >
    <a-button v-if="language === 'sql'" @click="btnSetValue">{{
      $t('query.editor.beauty')
    }}</a-button>
    <slot name="actions" />
  </div>
</template>

<script setup lang="ts">
  import * as monaco from 'monaco-editor';
  // monaco 0.5x 的 exports 映射（./* → ./esm/vs/*.js）下,worker 子路径需从包根重写
  import editorWorker from 'monaco-editor/editor/editor.worker?worker';
  import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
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
    jsonQuery?: boolean;
    redisCommand?: boolean;
    reviewLabel?: string;
    focusOnMount?: boolean;
    reviewSecondary?: boolean;
  }

  const props = withDefaults(defineProps<Props>(), {
    containerId: '',
    readonly: false,
    isQuery: false,
    focusOnMount: true,
  });

  const { t } = useI18n();

  const language = computed(() =>
    props.redisCommand ? 'redis' : props.jsonQuery ? 'json' : 'sql',
  );
  const getValBtnName = computed(
    () =>
      props.reviewLabel ||
      t(props.isQuery ? 'query.editor.query' : 'query.editor.test'),
  );

  const emit = defineEmits(['getValues', 'changeContent']);

  let model = {} as monaco.editor.IStandaloneCodeEditor;

  const selectedOrAll = () => {
    const selection = model.getSelection();
    return selection && !selection.isEmpty()
      ? model.getModel()!.getValueInRange(selection)
      : model.getValue();
  };
  const btnGetValue = () => emit('getValues', selectedOrAll());

  // 插入不覆盖选区或已有草稿，独立成一次可撤销的编辑，不触发执行。
  const insertQuery = (sql: string) => {
    const cursor = model.getPosition();
    const document = model.getModel();
    if (!cursor || !document) return;
    const line = document.getLineContent(cursor.lineNumber);
    const before = cursor.column > 1 ? '\n' : '';
    const after = cursor.column <= line.length ? '\n' : '';
    model.pushUndoStop();
    model.executeEdits('query-library', [
      {
        range: monaco.Range.fromPositions(cursor),
        text: before + sql + after,
        forceMoveMarkers: true,
      },
    ]);
    model.pushUndoStop();
    model.focus();
    const position = model.getPosition();
    if (position) model.revealPositionInCenterIfOutsideViewport(position);
  };

  const btnSetValue = () => {
    setEditorValue(model);
  };

  const setEditorValue = (ed: monaco.editor.ICodeEditor) => {
    ed.setValue(format(ed.getValue(), { language: 'mysql' }));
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
    label: getValBtnName.value,
    keybindings: [monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyE],
    contextMenuGroupId: 'navigation',
    contextMenuOrder: 1.5,
    run: function () {
      btnGetValue();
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
    if (!monaco.languages.getLanguages().some(({ id }) => id === 'redis')) {
      monaco.languages.register({ id: 'redis' });
      monaco.languages.setMonarchTokensProvider('redis', {
        tokenizer: {
          root: [
            [/^\s*[A-Za-z][\w.-]*/, 'keyword'],
            [/"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'/, 'string'],
            [/\b\d+\b/, 'number'],
          ],
        },
      });
    }
    model = monaco.editor.create(
      document.getElementById(props.containerId) as HTMLElement,
      {
        language: language.value,
        fontSize: 16,
        theme:
          localStorage.getItem('theme') === 'light' ? 'vs-light' : 'vs-dark',
        automaticLayout: true,
        readOnly: props.readonly,
        accessibilityHelpUrl: 'https://next.yearning.io',
      },
    );
    model.addAction(GetValueFunc);
    watch(
      language,
      (mode, _, onCleanup) => {
        const document = model.getModel();
        if (document) monaco.editor.setModelLanguage(document, mode);
        if (mode !== 'sql') return;
        const format = model.addAction(beautyFunc);
        const merge = props.isQuery ? undefined : model.addAction(mergeDDL);
        onCleanup(() => {
          format?.dispose();
          merge?.dispose();
        });
      },
      { immediate: true },
    );
    if (props.focusOnMount) model.focus();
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
    focus: () => model.focus(),
    selectedOrAll,
    insertQuery,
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
