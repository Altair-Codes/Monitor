<template>
  <el-dropdown trigger="click" @command="handleSelect">
    <button
      type="button"
      class="theme-mode-pill"
      :title="`当前外观：${currentLabel}（点击切换白日 / 夜晚 / 跟随系统）`"
    >
      <AppIcon :name="currentIcon" :size="13" />
      <span>{{ currentShortLabel }}</span>
      <AppIcon name="chevron-down" :size="11" class="pill-arrow" />
    </button>

    <template #dropdown>
      <el-dropdown-menu>
        <el-dropdown-item command="light">
          <div class="theme-option-row" :class="{ active: settingsStore.themeMode === 'light' }">
            <AppIcon name="sun" :size="14" />
            <span>白日模式</span>
            <AppIcon v-if="settingsStore.themeMode === 'light'" name="check" :size="13" class="check-mark" />
          </div>
        </el-dropdown-item>
        <el-dropdown-item command="dark">
          <div class="theme-option-row" :class="{ active: settingsStore.themeMode === 'dark' }">
            <AppIcon name="moon" :size="14" />
            <span>夜晚模式</span>
            <AppIcon v-if="settingsStore.themeMode === 'dark'" name="check" :size="13" class="check-mark" />
          </div>
        </el-dropdown-item>
        <el-dropdown-item command="system" divided>
          <div class="theme-option-row" :class="{ active: settingsStore.themeMode === 'system' }">
            <AppIcon name="monitor" :size="14" />
            <span>跟随系统（{{ settingsStore.resolvedTheme === 'dark' ? '当前夜晚' : '当前白日' }}）</span>
            <AppIcon v-if="settingsStore.themeMode === 'system'" name="check" :size="13" class="check-mark" />
          </div>
        </el-dropdown-item>
      </el-dropdown-menu>
    </template>
  </el-dropdown>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import AppIcon from './AppIcon.vue'
import { ThemeMode, useSettingsStore } from '../store/settings'

const settingsStore = useSettingsStore()

const currentIcon = computed(() => {
  if (settingsStore.themeMode === 'light') return 'sun'
  if (settingsStore.themeMode === 'dark') return 'moon'
  return 'monitor'
})

const currentShortLabel = computed(() => {
  if (settingsStore.themeMode === 'light') return '白日'
  if (settingsStore.themeMode === 'dark') return '夜晚'
  return settingsStore.resolvedTheme === 'dark' ? '自动·夜' : '自动·日'
})

const currentLabel = computed(() => {
  if (settingsStore.themeMode === 'light') return '白日模式'
  if (settingsStore.themeMode === 'dark') return '夜晚模式'
  return `跟随系统自适应 (${settingsStore.resolvedTheme === 'dark' ? '夜晚' : '白日'})`
})

const handleSelect = (mode: ThemeMode) => {
  if (mode === 'light' || mode === 'dark' || mode === 'system') {
    settingsStore.setThemeMode(mode)
  }
}
</script>

<style scoped>
.theme-mode-pill {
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
  transition: all 0.16s ease;
  white-space: nowrap;
}

.theme-mode-pill:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.pill-arrow {
  opacity: 0.65;
}

.theme-option-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 170px;
  font-size: 12.5px;
}

.theme-option-row.active {
  color: var(--accent-primary);
  font-weight: 600;
}

.check-mark {
  margin-left: auto;
  color: var(--accent-primary);
}
</style>
