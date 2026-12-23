<template>
  <el-popover
    v-model:visible="popoverVisible"
    trigger="click"
    placement="bottom-end"
    :width="560"
    :offset="8"
    :teleported="true"
    popper-class="theme-studio-popover"
  >
    <template #reference>
      <button
        type="button"
        class="theme-mode-pill"
        :title="triggerTooltip"
        @keydown.esc="popoverVisible = false"
      >
        <AppIcon :name="currentIcon" :size="13" />
        <span class="pill-swatch-pair" aria-hidden="true">
          <span class="pill-swatch-dot" :style="{ backgroundColor: currentPreset.swatches.canvas }" />
          <span class="pill-swatch-dot" :style="{ backgroundColor: currentPreset.swatches.accent2 }" />
        </span>
        <span class="pill-label">{{ currentPreset.name }}</span>
        <AppIcon name="chevron-down" :size="11" class="pill-arrow" />
      </button>
    </template>

    <div class="theme-studio" @keydown.esc="popoverVisible = false">
      <!-- 顶栏：标题 + 外观模式三态切换 -->
      <div class="studio-header">
        <div class="studio-title-group">
          <span class="studio-title">外观与主题</span>
          <span class="studio-count tabular-nums">{{ THEME_PRESETS.length }} 套</span>
        </div>

        <div class="mode-segment" role="group" aria-label="外观模式">
          <button
            v-for="opt in modeOptions"
            :key="opt.id"
            type="button"
            class="mode-seg-btn"
            :class="{ active: settingsStore.themeMode === opt.id }"
            @click="settingsStore.setThemeMode(opt.id)"
          >
            <AppIcon :name="opt.icon" :size="12" />
            <span>{{ opt.label }}</span>
          </button>
        </div>
      </div>

      <!-- 筛选与搜索栏 -->
      <div class="studio-toolbar">
        <div class="filter-tabs" role="tablist" aria-label="按明暗筛选主题">
          <button
            v-for="tab in filterTabs"
            :key="tab.id"
            type="button"
            class="filter-tab"
            :class="{ active: themeFilter === tab.id }"
            @click="themeFilter = tab.id"
          >
            {{ tab.label }}
          </button>
        </div>

        <div class="studio-search">
          <AppIcon name="search" :size="12" class="search-icon" />
          <input
            v-model="searchQuery"
            type="text"
            class="search-input"
            placeholder="搜索主题名称或风格..."
            aria-label="搜索主题"
          />
          <button
            v-if="searchQuery"
            type="button"
            class="search-clear"
            title="清空搜索"
            aria-label="清空搜索"
            @click="searchQuery = ''"
          >
            <AppIcon name="close" :size="11" />
          </button>
        </div>
      </div>

      <!-- 可滚动主题画廊 -->
      <div class="studio-gallery">
        <template v-if="showDarkSection && filteredDarkPresets.length > 0">
          <div class="section-heading">
            <AppIcon name="moon" :size="12" />
            <span>夜晚深色主题（{{ filteredDarkPresets.length }} 套）</span>
          </div>
          <div class="preset-grid">
            <button
              v-for="preset in filteredDarkPresets"
              :key="preset.id"
              type="button"
              class="preset-card"
              :class="{ active: currentPreset.id === preset.id }"
              :title="`${preset.name} — ${preset.subtitle}（配对浅色：${getPairedName(preset.pairedId)}）`"
              @click="handleSelectPreset(preset.id)"
            >
              <div
                class="mini-window is-dark"
                :style="{ backgroundColor: preset.swatches.canvas }"
              >
                <div
                  class="mini-sidebar"
                  :style="{ backgroundColor: preset.swatches.sidebar }"
                >
                  <span class="mini-pill" :style="{ backgroundColor: preset.swatches.accent1 }" />
                  <span class="mini-line w-full" />
                  <span class="mini-line w-short" />
                </div>
                <div class="mini-main">
                  <div class="mini-bar-row">
                    <span class="mini-chip wide" :style="{ backgroundColor: preset.swatches.card }" />
                    <span class="mini-chip mid" :style="{ backgroundColor: preset.swatches.accent2 }" />
                    <span class="mini-chip dot" :style="{ backgroundColor: preset.swatches.accent3 }" />
                  </div>
                  <div class="mini-card-row">
                    <span class="mini-block flex-1" :style="{ backgroundColor: preset.swatches.card }" />
                    <span class="mini-block narrow" :style="{ backgroundColor: preset.swatches.card }" />
                  </div>
                </div>
              </div>

              <div class="preset-meta">
                <div class="preset-text">
                  <span class="preset-name">{{ preset.name }}</span>
                  <span class="preset-sub">{{ preset.subtitle }}</span>
                </div>
                <span v-if="currentPreset.id === preset.id" class="preset-check" aria-hidden="true">
                  <AppIcon name="check" :size="11" :stroke-width="2.4" />
                </span>
              </div>
            </button>
          </div>
        </template>

        <template v-if="showLightSection && filteredLightPresets.length > 0">
          <div class="section-heading">
            <AppIcon name="sun" :size="12" />
            <span>白日浅色主题（{{ filteredLightPresets.length }} 套）</span>
          </div>
          <div class="preset-grid">
            <button
              v-for="preset in filteredLightPresets"
              :key="preset.id"
              type="button"
              class="preset-card"
              :class="{ active: currentPreset.id === preset.id }"
              :title="`${preset.name} — ${preset.subtitle}（配对深色：${getPairedName(preset.pairedId)}）`"
              @click="handleSelectPreset(preset.id)"
            >
              <div
                class="mini-window is-light"
                :style="{ backgroundColor: preset.swatches.canvas }"
              >
                <div
                  class="mini-sidebar"
                  :style="{ backgroundColor: preset.swatches.sidebar }"
                >
                  <span class="mini-pill" :style="{ backgroundColor: preset.swatches.accent1 }" />
                  <span class="mini-line w-full" />
                  <span class="mini-line w-short" />
                </div>
                <div class="mini-main">
                  <div class="mini-bar-row">
                    <span class="mini-chip wide" :style="{ backgroundColor: preset.swatches.card }" />
                    <span class="mini-chip mid" :style="{ backgroundColor: preset.swatches.accent2 }" />
                    <span class="mini-chip dot" :style="{ backgroundColor: preset.swatches.accent3 }" />
                  </div>
                  <div class="mini-card-row">
                    <span class="mini-block flex-1" :style="{ backgroundColor: preset.swatches.card }" />
                    <span class="mini-block narrow" :style="{ backgroundColor: preset.swatches.card }" />
                  </div>
                </div>
              </div>

              <div class="preset-meta">
                <div class="preset-text">
                  <span class="preset-name">{{ preset.name }}</span>
                  <span class="preset-sub">{{ preset.subtitle }}</span>
                </div>
                <span v-if="currentPreset.id === preset.id" class="preset-check" aria-hidden="true">
                  <AppIcon name="check" :size="11" :stroke-width="2.4" />
                </span>
              </div>
            </button>
          </div>
        </template>

        <div
          v-if="
            (!showDarkSection || filteredDarkPresets.length === 0) &&
            (!showLightSection || filteredLightPresets.length === 0)
          "
          class="studio-empty"
        >
          <span>未找到匹配「{{ searchQuery }}」的主题</span>
          <button type="button" class="empty-reset-btn" @click="searchQuery = ''">清空搜索</button>
        </div>
      </div>

      <!-- 底部快捷操作条 -->
      <div class="studio-footer">
        <div class="footer-status">
          <span class="footer-dot" :style="{ backgroundColor: currentPreset.swatches.accent2 }" />
          <span class="footer-label">
            当前：<strong>{{ currentPreset.name }}</strong>
            （{{ currentPreset.appearance === 'dark' ? '夜晚' : '白日' }}）
          </span>
        </div>

        <div class="footer-actions">
          <button
            type="button"
            class="footer-btn paired-btn"
            @click="settingsStore.switchToPairedPreset()"
          >
            <AppIcon :name="pairedPreset.appearance === 'dark' ? 'moon' : 'sun'" :size="11" />
            <span>切换配对：{{ pairedPreset.name }}</span>
          </button>
          <button
            v-if="isNonDefaultPreset"
            type="button"
            class="footer-btn reset-btn"
            @click="settingsStore.resetThemeToDefault()"
          >
            恢复默认
          </button>
        </div>
      </div>
    </div>
  </el-popover>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import AppIcon from './AppIcon.vue'
import { type ThemeMode, useSettingsStore } from '../store/settings'
import {
  DARK_THEME_PRESETS,
  DEFAULT_DARK_PRESET_ID,
  DEFAULT_LIGHT_PRESET_ID,
  LIGHT_THEME_PRESETS,
  THEME_PRESETS,
  type ThemePresetMeta,
  findThemePreset
} from '../utils/themePresets'

type ThemeFilterTab = 'all' | 'dark' | 'light'

const settingsStore = useSettingsStore()

const popoverVisible = ref(false)
const themeFilter = ref<ThemeFilterTab>('all')
const searchQuery = ref('')

const modeOptions: Array<{ id: ThemeMode; label: string; icon: string }> = [
  { id: 'light', label: '白日', icon: 'sun' },
  { id: 'dark', label: '夜晚', icon: 'moon' },
  { id: 'system', label: '跟随系统', icon: 'monitor' }
]

const filterTabs = computed<Array<{ id: ThemeFilterTab; label: string }>>(() => [
  { id: 'all', label: `全部 (${THEME_PRESETS.length})` },
  { id: 'dark', label: `夜晚 (${DARK_THEME_PRESETS.length})` },
  { id: 'light', label: `白日 (${LIGHT_THEME_PRESETS.length})` }
])

const currentPreset = computed(() => settingsStore.currentThemePresetMeta)
const pairedPreset = computed(() => settingsStore.pairedThemePresetMeta)

const currentIcon = computed(() => {
  if (settingsStore.themeMode === 'light') return 'sun'
  if (settingsStore.themeMode === 'dark') return 'moon'
  return 'monitor'
})

const triggerTooltip = computed(() => {
  if (settingsStore.themeMode === 'system') {
    return `跟随系统 · 当前 ${currentPreset.value.name}（点击切换 40 套主题）`
  }
  return `当前主题：${currentPreset.value.name}（点击切换 40 套主题）`
})

const isNonDefaultPreset = computed(() => {
  const defaultId =
    settingsStore.resolvedTheme === 'dark' ? DEFAULT_DARK_PRESET_ID : DEFAULT_LIGHT_PRESET_ID
  return currentPreset.value.id !== defaultId
})

const matchesQuery = (preset: ThemePresetMeta, q: string) => {
  if (!q) return true
  return (
    preset.name.toLowerCase().includes(q) ||
    preset.subtitle.toLowerCase().includes(q) ||
    preset.id.toLowerCase().includes(q)
  )
}

const normalizedQuery = computed(() => searchQuery.value.trim().toLowerCase())

const filteredDarkPresets = computed(() =>
  DARK_THEME_PRESETS.filter((p) => matchesQuery(p, normalizedQuery.value))
)

const filteredLightPresets = computed(() =>
  LIGHT_THEME_PRESETS.filter((p) => matchesQuery(p, normalizedQuery.value))
)

const showDarkSection = computed(() => themeFilter.value !== 'light')
const showLightSection = computed(() => themeFilter.value !== 'dark')

const getPairedName = (pairedId: string) => findThemePreset(pairedId).name

const handleSelectPreset = (presetId: string) => {
  settingsStore.setThemePreset(presetId)
}

const handleGlobalKeydown = (e: KeyboardEvent) => {
  if (e.key === 'Escape' && popoverVisible.value) {
    popoverVisible.value = false
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleGlobalKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleGlobalKeydown)
})
</script>

<style scoped>
.theme-mode-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 29px;
  padding: 0 9px;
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

.pill-swatch-pair {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
}

.pill-swatch-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  border: 1px solid var(--border-strong);
}

.pill-swatch-dot + .pill-swatch-dot {
  margin-left: -3px;
}

.pill-label {
  max-width: 110px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pill-arrow {
  opacity: 0.65;
  flex-shrink: 0;
}

.theme-studio {
  display: flex;
  flex-direction: column;
  width: 100%;
  max-width: calc(100vw - 24px);
  background: var(--surface-elevated);
  color: var(--text-primary);
}

.studio-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 12px 14px 10px;
  border-bottom: 1px solid var(--border-subtle);
}

.studio-title-group {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.studio-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
}

.studio-count {
  font-size: 11px;
  font-weight: 500;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  background: var(--surface-subtle);
  color: var(--text-muted);
  border: 1px solid var(--border-subtle);
}

.mode-segment {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 8px;
  background: var(--seg-track-bg);
  border: 1px solid var(--seg-track-border);
}

.mode-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.14s ease;
  white-space: nowrap;
}

.mode-seg-btn:hover {
  color: var(--text-primary);
}

.mode-seg-btn.active {
  background: var(--seg-active-bg);
  color: var(--seg-active-text);
  border-color: var(--seg-active-border);
  box-shadow: var(--seg-active-shadow);
}

.studio-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 9px 14px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--surface-canvas);
}

.filter-tabs {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 8px;
  background: var(--surface-subtle);
  border: 1px solid var(--border-subtle);
}

.filter-tab {
  height: 23px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.14s ease;
  white-space: nowrap;
}

.filter-tab:hover {
  color: var(--text-primary);
}

.filter-tab.active {
  background: var(--surface-card);
  color: var(--text-primary);
  border-color: var(--border-subtle);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08);
}

.studio-search {
  position: relative;
  display: flex;
  align-items: center;
  flex: 1;
  min-width: 150px;
  max-width: 210px;
  height: 27px;
  padding: 0 8px;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: var(--surface-card);
  transition: border-color 0.14s ease;
}

.studio-search:focus-within {
  border-color: var(--accent-cobalt);
}

.search-icon {
  color: var(--text-muted);
  flex-shrink: 0;
  margin-right: 6px;
}

.search-input {
  flex: 1;
  min-width: 0;
  border: none;
  outline: none;
  background: transparent;
  color: var(--text-primary);
  font-size: 11.5px;
  padding: 0;
}

.search-input::placeholder {
  color: var(--text-muted);
}

.search-clear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  border: none;
  border-radius: 50%;
  background: var(--surface-subtle);
  color: var(--text-muted);
  cursor: pointer;
  flex-shrink: 0;
  margin-left: 4px;
}

.search-clear:hover {
  color: var(--text-primary);
  background: var(--surface-hover);
}

.studio-gallery {
  max-height: 420px;
  overflow-y: auto;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.section-heading {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-secondary);
  margin-top: 2px;
}

.section-heading:not(:first-child) {
  margin-top: 6px;
}

.preset-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

@media (max-width: 560px) {
  .preset-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.preset-card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 7px;
  border-radius: 9px;
  border: 1px solid var(--border-subtle);
  background: var(--surface-canvas);
  text-align: left;
  cursor: pointer;
  transition: border-color 0.14s ease, background-color 0.14s ease, box-shadow 0.14s ease;
  min-width: 0;
}

.preset-card:hover {
  border-color: var(--border-strong);
  background: var(--surface-hover);
}

.preset-card.active {
  border-color: var(--accent-cobalt);
  background: var(--accent-cobalt-bg);
  box-shadow: 0 0 0 1px var(--accent-cobalt);
}

.mini-window {
  display: flex;
  width: 100%;
  height: 40px;
  border-radius: 6px;
  overflow: hidden;
  border: 1px solid rgba(15, 23, 42, 0.12);
}

.mini-window.is-dark {
  border-color: rgba(255, 255, 255, 0.12);
}

.mini-sidebar {
  display: flex;
  flex-direction: column;
  gap: 4px;
  width: 24px;
  flex-shrink: 0;
  padding: 5px 4px;
  border-right: 1px solid rgba(15, 23, 42, 0.08);
}

.mini-window.is-dark .mini-sidebar {
  border-right-color: rgba(255, 255, 255, 0.1);
}

.mini-pill {
  height: 5px;
  width: 13px;
  border-radius: 999px;
}

.mini-line {
  height: 3px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.14);
}

.mini-window.is-dark .mini-line {
  background: rgba(255, 255, 255, 0.2);
}

.mini-line.w-full {
  width: 100%;
}

.mini-line.w-short {
  width: 70%;
}

.mini-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  padding: 5px;
  gap: 4px;
}

.mini-bar-row {
  display: flex;
  align-items: center;
  gap: 3px;
}

.mini-chip {
  height: 6px;
  border-radius: 999px;
}

.mini-chip.wide {
  flex: 1;
  max-width: 34px;
}

.mini-chip.mid {
  width: 16px;
}

.mini-chip.dot {
  width: 10px;
}

.mini-card-row {
  display: flex;
  gap: 4px;
}

.mini-block {
  height: 12px;
  border-radius: 3px;
}

.mini-block.flex-1 {
  flex: 1;
}

.mini-block.narrow {
  width: 28px;
}

.preset-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-width: 0;
}

.preset-text {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  flex: 1;
}

.preset-name {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.preset-sub {
  font-size: 10px;
  color: var(--text-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.preset-check {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: var(--accent-cobalt);
  color: var(--accent-on-primary);
  flex-shrink: 0;
}

.studio-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 36px 12px;
  color: var(--text-muted);
  font-size: 12px;
}

.empty-reset-btn {
  padding: 4px 10px;
  border-radius: 6px;
  border: 1px solid var(--border-strong);
  background: var(--surface-card);
  color: var(--text-primary);
  font-size: 11.5px;
  cursor: pointer;
}

.studio-footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 9px 14px;
  border-top: 1px solid var(--border-subtle);
  background: var(--surface-canvas);
}

.footer-status {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  font-size: 11.5px;
  color: var(--text-secondary);
}

.footer-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
}

.footer-label {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.footer-label strong {
  color: var(--text-primary);
  font-weight: 600;
}

.footer-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.footer-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 9px;
  border-radius: 6px;
  border: 1px solid var(--border-strong);
  background: var(--surface-card);
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.14s ease;
  white-space: nowrap;
}

.footer-btn:hover {
  color: var(--text-primary);
  background: var(--surface-hover);
}

.footer-btn.paired-btn:hover {
  border-color: var(--accent-cobalt);
  color: var(--accent-cobalt);
}
</style>
