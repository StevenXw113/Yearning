import { watch } from 'vue';
import { useUserStore, useMenuStore, useOrderStore, pinia } from '@/store';

function wire(
  store: { $patch: (s: unknown) => void; $state: unknown },
  key: string,
) {
  const raw = sessionStorage.getItem(key);
  if (raw) {
    try {
      store.$patch(JSON.parse(raw));
    } catch {
      sessionStorage.removeItem(key);
    }
  }
  // 深度监听整段替换和嵌套更新。首次立即写，300ms 内的变更合并补写。
  let persistTimer: ReturnType<typeof setTimeout> | null = null;
  let pendingDirty = false;
  const writeNow = () =>
    sessionStorage.setItem(key, JSON.stringify(store.$state));
  watch(
    () => store.$state,
    () => {
      if (persistTimer !== null) {
        pendingDirty = true;
        return;
      }
      writeNow();
      persistTimer = setTimeout(() => {
        persistTimer = null;
        if (pendingDirty) {
          pendingDirty = false;
          writeNow();
        }
      }, 300);
    },
    { deep: true },
  );
}

export function setupSessionPersistence() {
  wire(useUserStore(pinia), 'user');
  wire(useMenuStore(pinia), 'menu');
  wire(useOrderStore(pinia), 'order');
}
