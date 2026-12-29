<template>
  <div class="jenkins-shell">
    <header class="jenkins-topbar" @mousedown="handleDesktopHeaderMouseDown" @dblclick="handleDesktopHeaderDblClick">
      <div class="topbar-left">
        <el-button class="apple-btn" :icon="ArrowLeft" @click="router.push('/')">返回大盘</el-button>
        <span class="divider">/</span>
        <span class="page-brand">
          <AppIcon name="jenkins" :size="15" />
          <span>Jenkins CI/CD 构建中心</span>
        </span>
      </div>

      <div class="topbar-right">
        <ThemeModeSwitch />

        <button
          type="button"
          class="privacy-pill"
          :class="{ active: settingsStore.hideSensitive }"
          :title="settingsStore.hideSensitive ? '已开启全局隐藏敏感信息（点击恢复明文显示）' : '开启全局隐藏敏感信息'"
          @click="settingsStore.toggleHideSensitive()"
        >
          <AppIcon :name="settingsStore.hideSensitive ? 'eye-off' : 'eye'" :size="13" />
          <span>{{ settingsStore.hideSensitive ? '已隐藏敏感信息' : '隐藏敏感信息' }}</span>
        </button>

        <DesktopWindowControls />
      </div>
    </header>

    <main class="jenkins-content">
      <JenkinsPanel />
    </main>
  </div>
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router'
import { ArrowLeft } from '@element-plus/icons-vue'
import AppIcon from '../components/AppIcon.vue'
import ThemeModeSwitch from '../components/ThemeModeSwitch.vue'
import DesktopWindowControls from '../components/DesktopWindowControls.vue'
import JenkinsPanel from '../components/JenkinsPanel.vue'
import { useSettingsStore } from '../store/settings'
import { handleDesktopHeaderDblClick, handleDesktopHeaderMouseDown } from '../utils/desktopWindow'

const router = useRouter()
const settingsStore = useSettingsStore()
</script>

<style scoped>
.jenkins-shell {
  height: 100vh;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  background: var(--bg-canvas);
}

.jenkins-topbar {
  height: 52px;
  min-height: 52px;
  position: sticky;
  top: 0;
  z-index: 100;
  display: flex;
  justify-content: space-between;
  align-items: center;
  background: var(--bg-toolbar);
  backdrop-filter: blur(20px) saturate(160%);
  -webkit-backdrop-filter: blur(20px) saturate(160%);
  border-bottom: 1px solid var(--border-hairline);
  padding: 0 var(--topbar-padding-right, 24px) 0 var(--topbar-padding-left, 20px);
  gap: 12px;
  user-select: none;
}

.topbar-left,
.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.divider {
  color: var(--border-strong);
}

.page-brand {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 14.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.privacy-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 29px;
  padding: 0 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}

.privacy-pill.active {
  background: var(--status-warn-bg);
  border-color: var(--status-warn-border);
  color: var(--status-warn);
}

.jenkins-content {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 16px 24px;
}
</style>
