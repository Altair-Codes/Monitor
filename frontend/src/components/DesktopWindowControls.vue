<template>
  <div v-if="hasCustomTitlebar" class="win-titlebar-controls" role="group" aria-label="窗口控制">
    <button
      type="button"
      class="win-ctrl-btn"
      title="最小化"
      aria-label="最小化窗口"
      @click="handleMinimize"
    >
      <svg width="11" height="11" viewBox="0 0 11 11" fill="none" aria-hidden="true">
        <line x1="1" y1="5.5" x2="10" y2="5.5" stroke="currentColor" stroke-width="1.15" />
      </svg>
    </button>

    <button
      type="button"
      class="win-ctrl-btn"
      :title="isMaximized ? '向下还原' : '最大化'"
      :aria-label="isMaximized ? '还原窗口' : '最大化窗口'"
      @click="handleToggleMaximize"
    >
      <svg v-if="!isMaximized" width="11" height="11" viewBox="0 0 11 11" fill="none" aria-hidden="true">
        <rect x="1.5" y="1.5" width="8" height="8" rx="0.8" stroke="currentColor" stroke-width="1.1" />
      </svg>
      <svg v-else width="11" height="11" viewBox="0 0 11 11" fill="none" aria-hidden="true">
        <path d="M3.2 3V1.8c0-.3.25-.55.55-.55h5.45c.3 0 .55.25.55.55v5.45c0 .3-.25.55-.55.55H8" stroke="currentColor" stroke-width="1.05" />
        <rect x="1.25" y="3.25" width="6.5" height="6.5" rx="0.6" stroke="currentColor" stroke-width="1.05" />
      </svg>
    </button>

    <button
      type="button"
      class="win-ctrl-btn is-close"
      title="关闭"
      aria-label="关闭窗口"
      @click="handleClose"
    >
      <svg width="11" height="11" viewBox="0 0 11 11" fill="none" aria-hidden="true">
        <line x1="1.6" y1="1.6" x2="9.4" y2="9.4" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
        <line x1="9.4" y1="1.6" x2="1.6" y2="9.4" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
      </svg>
    </button>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { getDesktopWindowBridge } from '../utils/desktopWindow'

const bridge = getDesktopWindowBridge()
const hasCustomTitlebar = Boolean(bridge?.hasCustomTitlebar)
const isMaximized = ref(
  typeof window !== 'undefined'
    ? Boolean((window as unknown as { __monitorWinMaximized?: boolean }).__monitorWinMaximized)
    : false
)

const onWindowStateEvent = (ev: Event) => {
  const detail = (ev as CustomEvent<{ maximized?: boolean }>).detail
  if (detail && typeof detail.maximized === 'boolean') {
    isMaximized.value = detail.maximized
  }
}

onMounted(async () => {
  if (!hasCustomTitlebar) return
  window.addEventListener('monitor-window-state', onWindowStateEvent)
  if (typeof bridge?.getWindowState === 'function') {
    try {
      const state = (await bridge.getWindowState()) as { maximized?: boolean } | null
      if (state && typeof state.maximized === 'boolean') {
        isMaximized.value = state.maximized
      }
    } catch {
      // 忽略初始化窗口状态查询失败
    }
  }
})

onBeforeUnmount(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('monitor-window-state', onWindowStateEvent)
  }
})

const handleMinimize = () => {
  bridge?.minimizeWindow?.().catch(() => {})
}

const handleToggleMaximize = async () => {
  try {
    const res = (await bridge?.toggleMaximize?.()) as { maximized?: boolean } | null
    if (res && typeof res.maximized === 'boolean') {
      isMaximized.value = res.maximized
    }
  } catch {
    // ignore
  }
}

const handleClose = () => {
  bridge?.closeWindow?.().catch(() => {})
}
</script>

<style scoped>
.win-titlebar-controls {
  display: inline-flex;
  align-items: stretch;
  align-self: stretch;
  margin-left: 6px;
  border-left: 1px solid var(--border-hairline);
  flex-shrink: 0;
}

.win-ctrl-btn {
  width: 42px;
  height: 100%;
  min-height: 51px;
  border: none;
  background: transparent;
  color: var(--ink-secondary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
  padding: 0;
  outline: none;
}

.win-ctrl-btn:hover {
  background: var(--bg-hover);
  color: var(--ink-primary);
}

.win-ctrl-btn:active {
  background: var(--border-hairline);
}

.win-ctrl-btn.is-close:hover {
  background: #c42b1c;
  color: #ffffff;
}

.win-ctrl-btn.is-close:active {
  background: #a52215;
  color: #ffffff;
}
</style>
