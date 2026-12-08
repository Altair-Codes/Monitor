<template>
  <el-config-provider :locale="zhCn">
    <div class="app-layout">
      <router-view />
      <DownloadTransferPanel />
    </div>
  </el-config-provider>
</template>

<script setup lang="ts">
import { ElConfigProvider } from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import DownloadTransferPanel from './components/DownloadTransferPanel.vue'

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
</script>

<style>
* {
  box-sizing: border-box;
  margin: 0;
  padding: 0;
}
body {
  font-family: var(--font-sans);
  background-color: var(--bg-canvas);
  color: var(--ink-primary);
  -webkit-font-smoothing: antialiased;
}
.app-layout {
  min-height: 100vh;
}
</style>
