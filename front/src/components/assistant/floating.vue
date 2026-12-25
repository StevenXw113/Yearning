<template>
  <a-tooltip
    :title="open ? '收起数据库 AI 助手' : '数据库 AI 助手'"
    placement="left"
  >
    <button
      ref="launcher"
      class="assistant-launcher"
      aria-label="打开或收起数据库 AI 助手"
      aria-haspopup="dialog"
      :aria-expanded="open"
      @click="open ? close() : (open = true)"
    >
      <RobotOutlined aria-hidden="true" />
    </button>
  </a-tooltip>
  <Teleport to="body"
    ><section
      v-if="open"
      ref="dialog"
      tabindex="-1"
      class="assistant-popover"
      :class="{ expanded }"
      role="dialog"
      aria-label="数据库 AI 助手"
      :aria-modal="false"
      @keydown.esc="onEscape"
      ><Assistant
        :expanded="expanded"
        @close="close"
        @resize="expanded = !expanded" /></section
  ></Teleport>
</template>
<script setup lang="ts">
  import { nextTick, ref, watch } from 'vue';
  import { useRoute } from 'vue-router';
  import { RobotOutlined } from '@ant-design/icons-vue';
  import Assistant from './assistant.vue';
  const open = ref(false),
    expanded = ref(false),
    launcher = ref<HTMLButtonElement>();
  const route = useRoute();
  const dialog = ref<HTMLElement>();
  watch(open, async (visible) => {
    if (!visible) return;
    await nextTick();
    dialog.value?.focus({ preventScroll: true });
  });
  function onEscape(event: KeyboardEvent) {
    if (
      event.defaultPrevented ||
      event.isComposing ||
      (event.target as Element)?.closest('.ant-select-open')
    )
      return;
    event.stopPropagation();
    close();
  }
  function close() {
    open.value = false;
    expanded.value = false;
    nextTick(() => launcher.value?.focus());
  }
  watch(
    () => route.path,
    () => {
      open.value = false;
      expanded.value = false;
    },
  );
</script>
<style scoped>
  .assistant-launcher {
    position: fixed;
    right: 24px;
    bottom: max(24px, env(safe-area-inset-bottom));
    z-index: 100;
    display: grid;
    place-items: center;
    width: 46px;
    height: 46px;
    border: 1px solid var(--ui-border);
    border-radius: 14px;
    font-size: 23px;
    background: var(--ui-surface);
    color: var(--ui-focus);
    box-shadow: 0 4px 18px rgb(16 36 62 / 14%);
    cursor: pointer;
    transition:
      background 160ms ease,
      transform 160ms ease;
  }
  .assistant-launcher:hover {
    background: var(--ui-accent-soft);
    transform: translateY(-2px);
  }
  .assistant-popover:focus {
    outline: none;
  }
  .assistant-popover {
    position: fixed;
    right: 24px;
    bottom: max(84px, calc(env(safe-area-inset-bottom) + 76px));
    z-index: 900;
    width: min(560px, calc(100vw - 32px));
    height: min(720px, calc(100dvh - 112px));
    overflow: hidden;
    border: 1px solid var(--ui-border);
    border-radius: 13px;
    background: var(--ui-surface);
    box-shadow:
      0 14px 54px rgb(16 36 62 / 18%),
      0 2px 10px rgb(16 36 62 / 7%);
  }
  @media (max-width: 991px) {
    .assistant-launcher {
      top: 6px;
      right: 12px;
      bottom: auto;
      width: 44px;
      height: 44px;
      border: 0;
      box-shadow: none;
      background: transparent;
    }
  }
  @media (max-width: 767px) {
    .assistant-popover {
      right: 8px;
      width: calc(100vw - 16px);
      bottom: max(8px, env(safe-area-inset-bottom));
      height: calc(100dvh - 72px - env(safe-area-inset-bottom));
    }
  }
  .assistant-popover.expanded {
    inset: 16px;
    width: auto;
    height: auto;
    max-width: none;
  }
  @media (max-width: 767px) {
    .assistant-popover.expanded {
      inset: 8px;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .assistant-launcher {
      transition: none;
    }
  }
</style>
