import { useIntervalFn } from '@vueuse/core';

// 后端不保证回复 pong，心跳仅用于防止代理空闲断连。
export function wsHeartbeat() {
  return {
    scheduler: (cb: () => void) =>
      useIntervalFn(cb, 5000, { immediate: false }),
    pongTimeout: Number.MAX_SAFE_INTEGER,
    message: 'ping',
  };
}
