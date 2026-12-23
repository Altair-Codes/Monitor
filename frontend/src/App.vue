<template>
  <el-config-provider :locale="zhCn">
    <div class="app-layout">
      <router-view />
      <DownloadTransferPanel />
      <OverlayScrollbar :top-offset="56" />
    </div>
  </el-config-provider>
</template>

<script setup lang="ts">
import { onMounted, onBeforeUnmount } from 'vue'
import { ElConfigProvider } from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import DownloadTransferPanel from './components/DownloadTransferPanel.vue'
import OverlayScrollbar from './components/OverlayScrollbar.vue'
import { hasFileDragPayload } from './utils/localUpload'

// 识别桌面容器平台：macOS WKWebView 注入 windowDragHandler，Windows WebView2 注入 __MONITOR_DESKTOP__
const detectDesktopPlatform = (): 'macos' | 'windows' | 'web' => {
  if ((window as any).webkit?.messageHandlers?.windowDragHandler) {
    return 'macos'
  }
  if ((window as any).__MONITOR_DESKTOP__?.platform === 'windows') {
    return 'windows'
  }
  return 'web'
}

if (typeof document !== 'undefined') {
  document.documentElement.dataset.platform = detectDesktopPlatform()
  if ((window as any).__MONITOR_DESKTOP__?.hasCustomTitlebar) {
    document.documentElement.dataset.customTitlebar = 'true'
  }
}

const preventExternalFileNavigation = (e: DragEvent) => {
  if (hasFileDragPayload(e.dataTransfer)) {
    e.preventDefault()
  }
}

onMounted(() => {
  window.addEventListener('dragover', preventExternalFileNavigation)
  window.addEventListener('drop', preventExternalFileNavigation)
})

onBeforeUnmount(() => {
  window.removeEventListener('dragover', preventExternalFileNavigation)
  window.removeEventListener('drop', preventExternalFileNavigation)
})
</script>

<style>
* {
  box-sizing: border-box;
  margin: 0;
  padding: 0;
}
html,
body {
  font-family: var(--font-sans);
  background-color: var(--bg-canvas);
  color: var(--ink-primary);
  text-rendering: optimizeLegibility;
  -webkit-font-smoothing: antialiased;
}
button,
input,
textarea,
select {
  font-family: inherit;
  font-variant-numeric: inherit;
}
.app-layout {
  min-height: 100vh;
}
</style>
