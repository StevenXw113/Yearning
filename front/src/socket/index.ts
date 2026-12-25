import { useIntervalFn } from '@vueuse/core';

// 推送接口不保证回复 pong。setTimeout 只能接收有符号 32 位毫秒值，超限会立即触发断连。
const MAX_TIMER_DELAY = 2_147_483_647;

export function wsHeartbeat(
  options: { canPing?: () => boolean; pongTimeout?: number } = {},
) {
  return {
    scheduler: (ping: () => void) =>
      useIntervalFn(
        () => {
          if (options.canPing?.() !== false) ping();
        },
        5000,
        { immediate: false },
      ),
    pongTimeout: options.pongTimeout ?? MAX_TIMER_DELAY,
    message: 'ping',
  };
}
