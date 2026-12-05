<template>
  <el-popover
    v-if="localDownloadState.supported"
    placement="bottom-end"
    :width="360"
    trigger="click"
  >
    <template #reference>
      <el-button
        size="small"
        class="apple-btn download-dir-trigger"
        :class="{ 'is-missing': hasMissingDefault }"
        :title="triggerTooltip"
      >
        <AppIcon name="folder" :size="13" style="margin-right: 4px;" />
        <span class="trigger-text">{{ triggerLabel }}</span>
      </el-button>
    </template>

    <div class="download-dir-popover">
      <div class="pop-header">
        <span class="pop-title">本机下载保存设置</span>
        <span v-if="hasMissingDefault" class="pop-badge warn">目录已失效</span>
        <span v-else-if="hasValidDefault" class="pop-badge ok">默认直存</span>
        <span v-else class="pop-badge neutral">每次弹窗选择</span>
      </div>

      <div class="pop-path-box">
        <div class="pop-path-label">当前策略</div>
        <div v-if="hasValidDefault" class="pop-path-val mono-val">
          {{ displayPath(localDownloadState.downloadDir) }}
        </div>
        <div v-else-if="hasMissingDefault" class="pop-path-val warn-text mono-val">
          {{ displayPath(localDownloadState.downloadDir) }}（目录不存在，下载时将弹窗重选）
        </div>
        <div v-else class="pop-path-val muted-text">
          未固定默认目录：每次点击下载将弹出系统保存窗口由你自选位置。
        </div>
      </div>

      <div class="pop-actions">
        <el-button
          size="small"
          type="primary"
          class="apple-btn primary-btn"
          :loading="busy"
          @click="handleChooseDir"
        >
          选择默认目录...
        </el-button>

        <el-button
          v-if="localDownloadState.systemDownloadsDir"
          size="small"
          class="apple-btn"
          :loading="busy"
          @click="handleUseSystemDownloads"
        >
          设为系统下载目录
        </el-button>

        <el-button
          v-if="hasValidDefault"
          size="small"
          class="apple-btn"
          :loading="busy"
          @click="handleOpenCurrentDir"
        >
          打开目录
        </el-button>

        <el-button
          v-if="localDownloadState.downloadDir"
          size="small"
          class="apple-btn"
          :loading="busy"
          @click="handleClearDefault"
        >
          清除默认（每次询问）
        </el-button>
      </div>
    </div>
  </el-popover>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import AppIcon from './AppIcon.vue'
import { useSettingsStore } from '../store/settings'
import {
  chooseDefaultDownloadDir,
  clearDefaultDownloadDir,
  localDownloadState,
  refreshLocalDownloadPrefs,
  revealSavedPath,
  setDefaultDownloadDir
} from '../utils/localDownload'

const settingsStore = useSettingsStore()
const busy = ref(false)

onMounted(() => {
  if (!localDownloadState.loaded) {
    void refreshLocalDownloadPrefs()
  }
})

const hasValidDefault = computed(
  () => Boolean(localDownloadState.downloadDir && localDownloadState.downloadDirExists)
)
const hasMissingDefault = computed(
  () => Boolean(localDownloadState.downloadDir && !localDownloadState.downloadDirExists)
)

function displayPath(p: string): string {
  if (!p) return ''
  return settingsStore.hideSensitive ? settingsStore.maskPath(p) : p
}

function tailFolderName(p: string): string {
  const norm = p.replace(/\\/g, '/').replace(/\/+$/, '')
  const seg = norm.split('/').filter(Boolean).pop()
  return seg || norm || '根目录'
}

const triggerLabel = computed(() => {
  if (hasMissingDefault.value) return '下载目录失效'
  if (hasValidDefault.value) {
    const folder = settingsStore.hideSensitive ? '•••' : tailFolderName(localDownloadState.downloadDir)
    return `保存至: ${folder}`
  }
  return '下载位置: 每次询问'
})

const triggerTooltip = computed(() => {
  if (hasValidDefault.value) {
    return `当前默认下载目录: ${displayPath(localDownloadState.downloadDir)}（点击更改或取消）`
  }
  if (hasMissingDefault.value) {
    return '原默认目录已不存在，点击重新选择'
  }
  return '当前未设默认目录，下载时每次弹出系统保存框（点击可设置默认目录）'
})

const handleChooseDir = async () => {
  busy.value = true
  try {
    await chooseDefaultDownloadDir()
  } catch (err: any) {
    ElMessage.error(`选择目录失败: ${err?.message || err}`)
  } finally {
    busy.value = false
  }
}

const handleUseSystemDownloads = async () => {
  if (!localDownloadState.systemDownloadsDir) return
  busy.value = true
  try {
    await setDefaultDownloadDir(localDownloadState.systemDownloadsDir)
    ElMessage.success(`已设为系统下载目录: ${localDownloadState.downloadDir}`)
  } catch (err: any) {
    ElMessage.error(`设置失败: ${err?.message || err}`)
  } finally {
    busy.value = false
  }
}

const handleOpenCurrentDir = async () => {
  if (!localDownloadState.downloadDir) return
  try {
    await revealSavedPath(localDownloadState.downloadDir)
  } catch (err: any) {
    ElMessage.error(`打开目录失败: ${err?.message || err}`)
  }
}

const handleClearDefault = async () => {
  busy.value = true
  try {
    await clearDefaultDownloadDir()
    ElMessage.success('已清除默认目录，下次下载将弹窗由你选择保存位置')
  } catch (err: any) {
    ElMessage.error(`清除失败: ${err?.message || err}`)
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
.download-dir-trigger.is-missing {
  border-color: var(--status-warn-border);
  color: var(--status-warn);
  background: var(--status-warn-bg);
}

.trigger-text {
  max-width: 170px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.download-dir-popover {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pop-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.pop-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
}

.pop-badge {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  font-weight: 500;
}

.pop-badge.ok {
  color: var(--status-ok);
  background: var(--status-ok-bg);
  border: 1px solid var(--status-ok-border);
}

.pop-badge.warn {
  color: var(--status-warn);
  background: var(--status-warn-bg);
  border: 1px solid var(--status-warn-border);
}

.pop-badge.neutral {
  color: var(--ink-secondary);
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
}

.pop-path-box {
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-sm);
  padding: 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.pop-path-label {
  font-size: 11px;
  color: var(--ink-muted);
}

.pop-path-val {
  font-size: 12px;
  color: var(--ink-primary);
  word-break: break-all;
  line-height: 1.45;
}

.pop-path-val.muted-text {
  color: var(--ink-secondary);
}

.pop-path-val.warn-text {
  color: var(--status-warn);
}

.pop-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
</style>
