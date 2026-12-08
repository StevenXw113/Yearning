<template>
  <template v-if="!isAssistantPage">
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
        <svg
          data-icon="dots-02"
          viewBox="0 0 24 24"
          width="23"
          height="23"
          fill="currentColor"
          aria-hidden="true"
        >
          <circle
            v-for="point in dots"
            :key="point.join(',')"
            :cx="point[0]"
            :cy="point[1]"
            r="1.6"
          />
        </svg>
      </button>
    </a-tooltip>
    <Teleport to="body"
      ><section
        v-if="open"
        class="assistant-popover"
        :class="{ expanded }"
        role="dialog"
        aria-label="数据库 AI 助手"
        :aria-modal="false"
        @keydown.esc.stop.prevent="close"
        ><Assistant
          compact
          :expanded="expanded"
          @close="close"
          @resize="expanded = !expanded" /></section
    ></Teleport>
  </template>
</template>
<script setup lang="ts">
  import { computed, nextTick, ref, watch } from 'vue';
  import { useRoute } from 'vue-router';
  import Assistant from './assistant.vue';
  const open = ref(false),
    expanded = ref(false),
    launcher = ref<HTMLButtonElement>();
  const route = useRoute();
  const isAssistantPage = computed(
    () => route.path === '/assistant' || route.path.startsWith('/advisor'),
  );
  const dots = [5, 12, 19].flatMap((x) => [5, 12, 19].map((y) => [x, y]));
  function close() {
    open.value = false;
    expanded.value = false;
    nextTick(() => launcher.value?.focus());
  }
  watch(
    () => route.path,
    () => {
      open.value = false;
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
    background: var(--ui-surface);
    color: var(--ui-text);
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
  .assistant-popover {
    position: fixed;
    right: 24px;
    bottom: max(84px, calc(env(safe-area-inset-bottom) + 76px));
    z-index: 900;
    width: min(540px, calc(100vw - 32px));
    height: min(720px, calc(100dvh - 112px));
    overflow: hidden;
    border: 1px solid var(--ui-border);
    border-radius: 13px;
    background: var(--ui-surface);
    box-shadow:
      0 14px 54px rgb(16 36 62 / 18%),
      0 2px 10px rgb(16 36 62 / 7%);
  }
  @media (max-width: 767px) {
    .assistant-launcher {
      right: 16px;
      bottom: max(16px, env(safe-area-inset-bottom));
    }
    .assistant-popover {
      right: 16px;
      bottom: max(76px, calc(env(safe-area-inset-bottom) + 68px));
      height: min(720px, calc(100dvh - 92px));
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
