<template>
  <aside
    class="term-dir-sidebar"
    :class="{ 'is-light': isLight, 'is-drag-over': isDragOver }"
    :style="sidebarCssVars"
    @dragenter.prevent.stop="handleDragEnter"
    @dragover.prevent.stop="handleDragOver"
    @dragleave.prevent.stop="handleDragLeave"
    @drop.prevent.stop="handleDrop"
  >
    <!-- 顶部栏：标题 + 跟随终端开关 + 快捷动作 -->
    <div class="sidebar-head">
      <div class="head-left">
        <AppIcon name="folder" :size="14" class="head-icon" />
        <span class="head-title">当前目录</span>
        <button
          type="button"
          class="follow-pill"
          :class="{ active: followCwd }"
          :title="followCwd ? '已开启：终端执行 cd 后自动同步右侧目录（点击关闭）' : '已关闭：右侧目录独立浏览（点击开启跟随终端）'"
          @click="toggleFollowCwd"
        >
          <span class="follow-dot"></span>
          <span>跟随终端</span>
        </button>
      </div>

      <div class="head-actions">
        <button
          type="button"
          class="icon-btn"
          :disabled="currentPath === '/' || loading"
          title="返回上一级目录"
          @click="goParent"
        >
          <AppIcon name="arrow-up" :size="13" />
        </button>
        <button
          type="button"
          class="icon-btn"
          :disabled="loading"
          title="刷新当前目录"
          @click="fetchDir()"
        >
          <AppIcon name="refresh" :size="13" :class="{ 'is-spinning': loading }" />
        </button>
        <button
          type="button"
          class="icon-btn"
          :class="{ active: showMkdirBar }"
          title="在当前目录新建文件夹"
          @click="toggleMkdirBar"
        >
          <span>+</span>
        </button>
        <button
          type="button"
          class="icon-btn mono-btn"
          :class="{ active: showHidden }"
          :title="showHidden ? '当前显示隐藏文件（点击隐藏）' : '当前隐藏点文件（点击显示隐藏文件）'"
          @click="toggleShowHidden"
        >
          .*
        </button>
        <button
          type="button"
          class="icon-btn"
          title="收起右侧目录与上传栏"
          @click="emit('close')"
        >
          <AppIcon name="close" :size="13" />
        </button>
      </div>
    </div>

    <!-- 路径导航与双向同步区 -->
    <div class="path-section">
      <div class="path-input-row">
        <input
          v-model="pathInput"
          type="text"
          class="path-input mono-val"
          placeholder="输入绝对路径回车跳转，例如 /opt/app"
          :title="settingsStore.maskPath(currentPath)"
          @keyup.enter="jumpToInputPath"
        />
        <button type="button" class="path-go-btn" :disabled="loading" @click="jumpToInputPath">
          前往
        </button>
      </div>

      <div class="path-quick-row">
        <button
          type="button"
          class="mini-action-btn"
          :disabled="!connected"
          :title="connected ? '在左侧终端执行 cd 切换到此目录' : '终端未连接'"
          @click="emit('cd-terminal', currentPath)"
        >
          <AppIcon name="terminal" :size="11" />
          <span>终端 cd</span>
        </button>

        <button
          v-if="terminalCwd && terminalCwd !== currentPath"
          type="button"
          class="mini-action-btn is-accent"
          :title="`回到终端当前工作目录：${settingsStore.maskPath(terminalCwd)}`"
          @click="syncBackToTerminalCwd"
        >
          <AppIcon name="crosshair" :size="11" />
          <span>回到终端目录</span>
        </button>

        <button
          type="button"
          class="mini-action-btn"
          title="复制当前绝对路径"
          @click="handleCopyPath(currentPath)"
        >
          <AppIcon name="copy" :size="11" />
          <span>复制路径</span>
        </button>
      </div>
    </div>

    <!-- 内联新建文件夹输入条 -->
    <div v-if="showMkdirBar" class="mkdir-inline-bar">
      <input
        ref="mkdirInputRef"
        v-model="newDirName"
        type="text"
        class="mkdir-input mono-val"
        placeholder="输入新文件夹名称..."
        @keyup.enter="handleCreateDir"
        @keyup.esc="showMkdirBar = false"
      />
      <button
        type="button"
        class="mkdir-confirm-btn"
        :disabled="!newDirName.trim() || creatingDir"
        @click="handleCreateDir"
      >
        {{ creatingDir ? '...' : '创建' }}
      </button>
      <button type="button" class="mkdir-cancel-btn" @click="showMkdirBar = false">取消</button>
    </div>

    <!-- 上传到当前目录区域（支持点击选择与直接拖拽文件） -->
    <div class="upload-bar">
      <input
        ref="fileInputRef"
        type="file"
        multiple
        class="hidden-file-input"
        @change="handleFileChosen"
      />
      <button
        type="button"
        class="upload-primary-btn"
        :disabled="uploading || pickingFiles"
        :title="`选择本地文件直接上传到 ${settingsStore.maskPath(currentPath)}（也支持直接拖入本栏）`"
        @click="triggerFilePicker"
      >
        <AppIcon name="upload" :size="13" />
        <span>{{ uploading ? `上传中 (${uploadingProgressText})` : '上传文件到当前目录' }}</span>
      </button>
      <label class="overwrite-toggle" title="若远端存在同名文件则直接覆盖">
        <input v-model="uploadOverwrite" type="checkbox" />
        <span>覆盖</span>
      </label>
    </div>

    <!-- 紧凑上传任务队列（仅在有上传记录时显示） -->
    <div v-if="uploadQueue.length > 0" class="upload-queue-box">
      <div class="queue-header">
        <span class="queue-summary tabular-nums">
          上传队列 · {{ uploadDoneCount }}/{{ uploadQueue.length }}
        </span>
        <div class="queue-header-actions">
          <button
            v-if="!uploading && hasFailedUploads"
            type="button"
            class="queue-link-btn"
            @click="retryFailedUploads"
          >
            重试失败
          </button>
          <button
            v-if="!uploading"
            type="button"
            class="queue-link-btn"
            @click="clearUploadQueue"
          >
            清空
          </button>
        </div>
      </div>
      <div class="queue-items">
        <div v-for="item in uploadQueue" :key="item.id" class="queue-row">
          <span class="queue-name mono-val" :title="item.name">{{ item.name }}</span>
          <span class="queue-size tabular-nums">{{ formatLocalBytes(item.size) }}</span>
          <span
            class="queue-status"
            :class="`st-${item.status}`"
            :title="item.error || ''"
          >
            {{
              item.status === 'uploading'
                ? '上传中'
                : item.status === 'done'
                  ? '成功'
                  : item.status === 'error'
                    ? '失败'
                    : '排队'
            }}
          </span>
        </div>
      </div>
    </div>

    <!-- 查询/过滤当前目录文件 -->
    <div class="filter-bar">
      <AppIcon name="search" :size="12" class="filter-icon" />
      <input
        v-model="filterQuery"
        type="text"
        class="filter-input"
        placeholder="查询/过滤当前目录文件..."
      />
      <button
        v-if="filterQuery"
        type="button"
        class="filter-clear"
        title="清空筛选"
        @click="filterQuery = ''"
      >
        ×
      </button>
      <span class="entry-count tabular-nums">{{ filteredEntries.length }} 项</span>
    </div>

    <!-- 目录项列表 -->
    <div class="entries-body">
      <div v-if="loading && entries.length === 0" class="state-box">
        正在读取目录...
      </div>
      <div v-else-if="loadError" class="state-box is-error">
        <div class="error-text">{{ loadError }}</div>
        <button type="button" class="retry-btn" @click="fetchDir()">重新加载</button>
      </div>
      <div v-else-if="filteredEntries.length === 0" class="state-box">
        {{ filterQuery ? '当前目录无匹配文件' : '目录为空，可将本地文件直接拖入此处上传' }}
      </div>

      <div v-else class="entry-list">
        <div
          v-for="entry in filteredEntries"
          :key="entry.path"
          class="entry-row"
          :class="{ 'is-dir': entry.type === 'dir' }"
          @click="entry.type === 'dir' ? navigateTo(entry.path) : undefined"
        >
          <AppIcon
            :name="entry.type === 'dir' ? 'folder' : (entry.type === 'link' ? 'arrow-right' : 'document')"
            :size="13"
            class="entry-icon"
            :class="`type-${entry.type}`"
          />
          <div class="entry-main">
            <span
              class="entry-name mono-val"
              :title="`${entry.name}\n${entry.mode} ${entry.owner}\n${entry.modTimeStr}${entry.linkTarget ? `\n-> ${entry.linkTarget}` : ''}`"
            >
              {{ entry.name }}
            </span>
          </div>

          <span class="entry-meta tabular-nums">
            {{ entry.type === 'dir' ? '目录' : entry.sizeHuman }}
          </span>

          <div class="entry-actions" @click.stop>
            <button
              v-if="entry.type === 'dir' && connected"
              type="button"
              class="row-btn"
              title="在终端 cd 进入该目录"
              @click="emit('cd-terminal', entry.path)"
            >
              cd
            </button>
            <button
              v-if="entry.type !== 'dir'"
              type="button"
              class="row-btn"
              title="下载该文件到本地"
              @click="handleDownload(entry)"
            >
              <AppIcon name="download" :size="11" />
            </button>
            <button
              v-if="connected"
              type="button"
              class="row-btn"
              title="将路径插入终端光标处"
              @click="emit('insert-path', entry.path)"
            >
              <AppIcon name="terminal" :size="11" />
            </button>
            <button
              type="button"
              class="row-btn"
              title="复制完整路径"
              @click="handleCopyPath(entry.path)"
            >
              <AppIcon name="copy" :size="11" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 拖拽文件上传悬浮提示层 -->
    <div v-if="isDragOver" class="drag-overlay">
      <div class="drag-overlay-card">
        <AppIcon name="upload" :size="24" />
        <div class="drag-overlay-title">松开鼠标上传到当前目录</div>
        <div class="drag-overlay-path mono-val">{{ settingsStore.maskPath(currentPath) }}</div>
      </div>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import AppIcon from './AppIcon.vue'
import {
  createServerDir,
  listServerFiles,
  type ServerFileEntry,
  type ServerFileListResult
} from '../api'
import { useSettingsStore } from '../store/settings'
import { downloadServerFile } from '../utils/localDownload'
import {
  copyTextToClipboard,
  createFileQueueEntries,
  extractDroppedFiles,
  formatLocalBytes,
  hasFileDragPayload,
  openLocalFilePicker,
  releaseUploadQueueResources,
  splitNativeDroppedItems,
  subscribeNativeFileDrop,
  uploadQueueEntry,
  type UploadQueueEntry
} from '../utils/localUpload'
import {
  normalizePosixPath,
  resolveUserHomeDir,
  type TerminalThemeId,
  type TerminalThemePreset
} from '../utils/terminalTheme'

const props = withDefaults(defineProps<{
  serverId: string
  serverUser?: string
  active?: boolean
  connected?: boolean
  terminalCwd?: string
  themeId: TerminalThemeId
  preset: TerminalThemePreset
}>(), {
  serverUser: '',
  active: true,
  connected: false,
  terminalCwd: ''
})

const emit = defineEmits<{
  close: []
  'cd-terminal': [path: string]
  'insert-path': [path: string]
}>()

const settingsStore = useSettingsStore()

const isLight = computed(() => props.themeId === 'crisp-light')
const sidebarCssVars = computed(() => ({
  '--ts-bg': isLight.value ? '#f8fafc' : props.preset.shellBg,
  '--ts-header-bg': props.preset.toolbarBg,
  '--ts-border': props.preset.borderColor,
  '--ts-title': props.preset.titleColor,
  '--ts-muted': props.preset.mutedColor,
  '--ts-input-bg': isLight.value ? '#ffffff' : 'rgba(15, 23, 42, 0.55)',
  '--ts-hover-bg': isLight.value ? 'rgba(37, 99, 235, 0.08)' : 'rgba(148, 163, 184, 0.12)',
  '--ts-accent': isLight.value ? '#2563eb' : '#60a5fa'
}))

const initialDir = () =>
  props.terminalCwd
    ? normalizePosixPath(props.terminalCwd)
    : resolveUserHomeDir(props.serverUser)

const currentPath = ref<string>(initialDir())
const pathInput = ref<string>(currentPath.value)
const entries = ref<ServerFileEntry[]>([])
const loading = ref(false)
const loadError = ref('')
const showHidden = ref(false)
const filterQuery = ref('')
const followCwd = ref(true)

const showMkdirBar = ref(false)
const newDirName = ref('')
const creatingDir = ref(false)
const mkdirInputRef = ref<HTMLInputElement | null>(null)

const fileInputRef = ref<HTMLInputElement | null>(null)
const uploadOverwrite = ref(true)
const uploadQueue = ref<UploadQueueEntry[]>([])
const uploading = ref(false)
const pickingFiles = ref(false)
const isDragOver = ref(false)

let dragDepth = 0
let fetchSeq = 0
let cwdSyncTimer: number | null = null
let unsubscribeNativeDrop: (() => void) | null = null
let initialFallbackDone = false

const filteredEntries = computed(() => {
  const q = filterQuery.value.trim().toLowerCase()
  const list = q
    ? entries.value.filter((item) => item.name.toLowerCase().includes(q))
    : entries.value
  return [...list].sort((a, b) => {
    const aDir = a.type === 'dir' ? 0 : 1
    const bDir = b.type === 'dir' ? 0 : 1
    if (aDir !== bDir) return aDir - bDir
    return a.name.localeCompare(b.name)
  })
})

const uploadDoneCount = computed(
  () => uploadQueue.value.filter((item) => item.status === 'done').length
)
const hasFailedUploads = computed(
  () => uploadQueue.value.some((item) => item.status === 'error')
)
const uploadingProgressText = computed(() => {
  const total = uploadQueue.value.length
  const done = uploadDoneCount.value
  return total > 0 ? `${Math.min(done + 1, total)}/${total}` : '...'
})

const fetchDir = async (targetPath?: string, allowHomeFallback = false) => {
  const dir = normalizePosixPath(targetPath ?? currentPath.value)
  const seq = ++fetchSeq
  loading.value = true
  loadError.value = ''

  try {
    const resp = await listServerFiles(props.serverId, {
      path: dir,
      showHidden: showHidden.value,
      limit: 500
    })
    if (seq !== fetchSeq) return
    const data = (resp as unknown as { data?: ServerFileListResult })?.data
    currentPath.value = normalizePosixPath(data?.path || dir)
    pathInput.value = currentPath.value
    entries.value = Array.isArray(data?.entries) ? data.entries : []
  } catch (err: any) {
    if (seq !== fetchSeq) return
    if (allowHomeFallback && !initialFallbackDone && dir !== '/') {
      initialFallbackDone = true
      currentPath.value = '/'
      pathInput.value = '/'
      await fetchDir('/', false)
      return
    }
    loadError.value = err?.message || '读取目录失败'
  } finally {
    if (seq === fetchSeq) {
      loading.value = false
    }
  }
}

const navigateTo = (targetPath: string) => {
  const normalized = normalizePosixPath(targetPath)
  currentPath.value = normalized
  pathInput.value = normalized
  filterQuery.value = ''
  fetchDir(normalized)
}

const goParent = () => {
  if (currentPath.value === '/') return
  const parts = currentPath.value.split('/').filter(Boolean)
  parts.pop()
  navigateTo('/' + parts.join('/'))
}

const jumpToInputPath = () => {
  const raw = pathInput.value.trim()
  if (!raw) return
  if (raw === '~' || raw.startsWith('~/')) {
    const home = resolveUserHomeDir(props.serverUser)
    navigateTo(raw === '~' ? home : `${home}${raw.slice(1)}`)
    return
  }
  navigateTo(raw)
}

const toggleFollowCwd = () => {
  followCwd.value = !followCwd.value
  if (followCwd.value && props.terminalCwd && props.terminalCwd !== currentPath.value) {
    navigateTo(props.terminalCwd)
  }
}

const syncBackToTerminalCwd = () => {
  if (!props.terminalCwd) return
  navigateTo(props.terminalCwd)
}

const toggleShowHidden = () => {
  showHidden.value = !showHidden.value
  fetchDir()
}

const toggleMkdirBar = () => {
  showMkdirBar.value = !showMkdirBar.value
  if (showMkdirBar.value) {
    newDirName.value = ''
    nextTick(() => mkdirInputRef.value?.focus())
  }
}

const handleCreateDir = async () => {
  const name = newDirName.value.trim()
  if (!name || creatingDir.value) return
  creatingDir.value = true
  try {
    await createServerDir(props.serverId, currentPath.value, name)
    ElMessage.success(`已创建目录 ${name}`)
    showMkdirBar.value = false
    newDirName.value = ''
    await fetchDir()
  } catch (err: any) {
    ElMessage.error(`创建目录失败: ${err?.message || '未知错误'}`)
  } finally {
    creatingDir.value = false
  }
}

const handleCopyPath = async (targetPath: string) => {
  try {
    await copyTextToClipboard(targetPath)
    ElMessage.success(`已复制路径: ${settingsStore.maskPath(targetPath)}`)
  } catch (err: any) {
    ElMessage.error(`复制失败: ${err?.message || '剪贴板不可用'}`)
  }
}

const handleDownload = async (entry: ServerFileEntry) => {
  try {
    await downloadServerFile(props.serverId, entry.path, entry.name)
  } catch (err: any) {
    ElMessage.error(`下载失败: ${err?.message || '未知错误'}`)
  }
}

const warnSkippedDirs = (skippedDirs: string[]) => {
  if (skippedDirs.length === 0) return
  ElMessage.warning(`已跳过文件夹（仅支持上传文件）：${skippedDirs.slice(0, 3).join('、')}`)
}

const runUploadLoop = async () => {
  if (uploading.value) return
  uploading.value = true
  let successCount = 0
  let failCount = 0
  const destDir = currentPath.value

  try {
    for (const item of uploadQueue.value) {
      if (item.status !== 'pending') continue
      item.status = 'uploading'
      item.error = ''
      try {
        await uploadQueueEntry(props.serverId, destDir, item, uploadOverwrite.value)
        item.status = 'done'
        successCount++
      } catch (err: any) {
        item.status = 'error'
        item.error = err?.message || '上传失败'
        failCount++
      }
    }
  } finally {
    uploading.value = false
  }

  if (successCount > 0) {
    ElMessage.success(`已上传 ${successCount} 个文件到 ${settingsStore.maskPath(destDir)}`)
    if (destDir === currentPath.value) {
      await fetchDir()
    }
  }
  if (failCount > 0) {
    ElMessage.error(`有 ${failCount} 个文件上传失败，可在队列中重试`)
  }
}

const enqueueAndUpload = (newEntries: UploadQueueEntry[]) => {
  if (!newEntries || newEntries.length === 0) return
  // 若上一轮全部已完成，新一轮开始前自动清理旧完成项
  if (!uploading.value && uploadQueue.value.every((i) => i.status === 'done')) {
    uploadQueue.value = []
  }
  uploadQueue.value.push(...newEntries)
  void runUploadLoop()
}

const retryFailedUploads = () => {
  for (const item of uploadQueue.value) {
    if (item.status === 'error') {
      item.status = 'pending'
      item.error = ''
    }
  }
  void runUploadLoop()
}

const clearUploadQueue = () => {
  if (uploading.value) return
  releaseUploadQueueResources(uploadQueue.value)
  uploadQueue.value = []
}

const triggerFilePicker = async () => {
  if (uploading.value || pickingFiles.value) return
  pickingFiles.value = true
  try {
    const res = await openLocalFilePicker(fileInputRef.value, {
      multiple: true,
      prompt: `选择要上传到 ${currentPath.value} 的本地文件`
    })
    if (res.usedNativePicker && !res.cancelled && res.entries.length > 0) {
      enqueueAndUpload(res.entries)
    }
  } finally {
    pickingFiles.value = false
  }
}

const handleFileChosen = (e: Event) => {
  const input = e.target as HTMLInputElement
  if (input.files && input.files.length > 0) {
    enqueueAndUpload(createFileQueueEntries(Array.from(input.files)))
  }
  input.value = ''
}

const handleDragEnter = (e: DragEvent) => {
  if (!hasFileDragPayload(e.dataTransfer)) return
  dragDepth++
  isDragOver.value = true
}

const handleDragOver = (e: DragEvent) => {
  if (!hasFileDragPayload(e.dataTransfer)) return
  if (e.dataTransfer) {
    e.dataTransfer.dropEffect = 'copy'
  }
  isDragOver.value = true
}

const handleDragLeave = () => {
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) {
    isDragOver.value = false
  }
}

const handleDrop = (e: DragEvent) => {
  dragDepth = 0
  isDragOver.value = false
  const { files, skippedDirs } = extractDroppedFiles(e.dataTransfer)
  warnSkippedDirs(skippedDirs)
  if (files.length > 0) {
    enqueueAndUpload(createFileQueueEntries(files))
  }
}

const detachNativeDrop = () => {
  if (unsubscribeNativeDrop) {
    unsubscribeNativeDrop()
    unsubscribeNativeDrop = null
  }
  dragDepth = 0
  isDragOver.value = false
}

const syncNativeDropSubscription = () => {
  if (props.active) {
    if (!unsubscribeNativeDrop) {
      unsubscribeNativeDrop = subscribeNativeFileDrop({
        onDragState: (state) => {
          if (state === 'enter') {
            isDragOver.value = true
          } else {
            dragDepth = 0
            isDragOver.value = false
          }
        },
        onDrop: (items) => {
          dragDepth = 0
          isDragOver.value = false
          const { entries: dropped, skippedDirs } = splitNativeDroppedItems(items)
          warnSkippedDirs(skippedDirs)
          if (dropped.length > 0) {
            enqueueAndUpload(dropped)
          }
        }
      })
    }
  } else {
    detachNativeDrop()
  }
}

watch(
  () => props.active,
  () => {
    syncNativeDropSubscription()
  }
)

watch(
  () => props.terminalCwd,
  (nextCwd, prevCwd) => {
    if (!nextCwd || nextCwd === prevCwd || !followCwd.value) return
    const normalized = normalizePosixPath(nextCwd)
    if (normalized === currentPath.value) return
    if (cwdSyncTimer !== null) {
      window.clearTimeout(cwdSyncTimer)
    }
    cwdSyncTimer = window.setTimeout(() => {
      cwdSyncTimer = null
      if (followCwd.value && normalized !== currentPath.value) {
        navigateTo(normalized)
      }
    }, 220)
  }
)

onMounted(() => {
  syncNativeDropSubscription()
  fetchDir(currentPath.value, !props.terminalCwd)
})

onBeforeUnmount(() => {
  if (cwdSyncTimer !== null) {
    window.clearTimeout(cwdSyncTimer)
    cwdSyncTimer = null
  }
  detachNativeDrop()
  releaseUploadQueueResources(uploadQueue.value)
})
</script>

<style scoped>
.term-dir-sidebar {
  position: relative;
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
  min-width: 240px;
  max-width: 560px;
  height: 100%;
  min-height: 0;
  background: var(--ts-bg);
  color: var(--ts-title);
  border-left: 1px solid var(--ts-border);
  overflow: hidden;
  font-size: 12px;
}

.sidebar-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 7px 10px;
  background: var(--ts-header-bg);
  border-bottom: 1px solid var(--ts-border);
  flex-shrink: 0;
}

.head-left {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.head-icon {
  color: var(--ts-accent);
  flex-shrink: 0;
}

.head-title {
  font-size: 12.5px;
  font-weight: 600;
  white-space: nowrap;
}

.follow-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 20px;
  padding: 0 7px;
  border-radius: 999px;
  border: 1px solid var(--ts-border);
  background: transparent;
  color: var(--ts-muted);
  font-size: 10.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.14s ease;
}

.follow-pill.active {
  border-color: rgba(34, 197, 94, 0.4);
  background: rgba(34, 197, 94, 0.14);
  color: #4ade80;
}

.term-dir-sidebar.is-light .follow-pill.active {
  color: #15803d;
  background: rgba(22, 163, 74, 0.12);
}

.follow-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
}

.head-actions {
  display: flex;
  align-items: center;
  gap: 3px;
  flex-shrink: 0;
}

.icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  height: 24px;
  padding: 0 5px;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  color: var(--ts-muted);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.12s ease;
}

.icon-btn:hover:not(:disabled) {
  background: var(--ts-hover-bg);
  color: var(--ts-title);
}

.icon-btn.active {
  background: rgba(59, 130, 246, 0.18);
  border-color: rgba(59, 130, 246, 0.36);
  color: var(--ts-accent);
}

.icon-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.mono-btn {
  font-family: var(--font-mono);
  font-size: 11px;
}

.is-spinning {
  animation: ts-spin 0.8s linear infinite;
}

@keyframes ts-spin {
  to {
    transform: rotate(360deg);
  }
}

.path-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px 10px;
  border-bottom: 1px solid var(--ts-border);
  flex-shrink: 0;
}

.path-input-row {
  display: flex;
  align-items: center;
  gap: 5px;
}

.path-input {
  flex: 1;
  min-width: 0;
  height: 26px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid var(--ts-border);
  background: var(--ts-input-bg);
  color: var(--ts-title);
  font-size: 11.5px;
  outline: none;
  transition: border-color 0.14s ease;
}

.path-input:focus {
  border-color: var(--ts-accent);
}

.path-go-btn {
  height: 26px;
  padding: 0 9px;
  border-radius: 6px;
  border: 1px solid var(--ts-border);
  background: var(--ts-header-bg);
  color: var(--ts-title);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  flex-shrink: 0;
}

.path-go-btn:hover:not(:disabled) {
  border-color: var(--ts-accent);
  color: var(--ts-accent);
}

.path-quick-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
}

.mini-action-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 7px;
  border-radius: 5px;
  border: 1px solid var(--ts-border);
  background: transparent;
  color: var(--ts-muted);
  font-size: 11px;
  cursor: pointer;
  transition: all 0.12s ease;
}

.mini-action-btn:hover:not(:disabled) {
  background: var(--ts-hover-bg);
  color: var(--ts-title);
}

.mini-action-btn.is-accent {
  border-color: rgba(59, 130, 246, 0.35);
  background: rgba(59, 130, 246, 0.14);
  color: var(--ts-accent);
}

.mini-action-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.mkdir-inline-bar {
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--ts-border);
  background: var(--ts-header-bg);
  flex-shrink: 0;
}

.mkdir-input {
  flex: 1;
  min-width: 0;
  height: 24px;
  padding: 0 7px;
  border-radius: 5px;
  border: 1px solid var(--ts-border);
  background: var(--ts-input-bg);
  color: var(--ts-title);
  font-size: 11.5px;
  outline: none;
}

.mkdir-input:focus {
  border-color: var(--ts-accent);
}

.mkdir-confirm-btn,
.mkdir-cancel-btn {
  height: 24px;
  padding: 0 8px;
  border-radius: 5px;
  border: 1px solid var(--ts-border);
  font-size: 11px;
  cursor: pointer;
  flex-shrink: 0;
}

.mkdir-confirm-btn {
  background: #2563eb;
  border-color: #2563eb;
  color: #ffffff;
}

.mkdir-confirm-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.mkdir-cancel-btn {
  background: transparent;
  color: var(--ts-muted);
}

.upload-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-bottom: 1px solid var(--ts-border);
  flex-shrink: 0;
}

.hidden-file-input {
  display: none;
}

.upload-primary-btn {
  flex: 1;
  min-width: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px dashed rgba(59, 130, 246, 0.55);
  background: rgba(59, 130, 246, 0.14);
  color: var(--ts-accent);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  transition: all 0.14s ease;
}

.upload-primary-btn:hover:not(:disabled) {
  background: rgba(59, 130, 246, 0.22);
  border-style: solid;
}

.upload-primary-btn:disabled {
  opacity: 0.65;
  cursor: wait;
}

.overwrite-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--ts-muted);
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
  user-select: none;
}

.overwrite-toggle input {
  accent-color: #2563eb;
  cursor: pointer;
}

.upload-queue-box {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--ts-border);
  background: var(--ts-header-bg);
  max-height: 116px;
  overflow-y: auto;
  flex-shrink: 0;
}

.queue-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  color: var(--ts-muted);
}

.queue-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.queue-link-btn {
  border: none;
  background: transparent;
  color: var(--ts-accent);
  font-size: 11px;
  cursor: pointer;
  padding: 0;
}

.queue-items {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.queue-row {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
}

.queue-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.queue-size {
  color: var(--ts-muted);
  font-size: 10.5px;
  flex-shrink: 0;
}

.queue-status {
  font-size: 10px;
  padding: 1px 5px;
  border-radius: 4px;
  flex-shrink: 0;
}

.queue-status.st-pending {
  background: rgba(148, 163, 184, 0.16);
  color: var(--ts-muted);
}

.queue-status.st-uploading {
  background: rgba(245, 158, 11, 0.18);
  color: #fbbf24;
}

.queue-status.st-done {
  background: rgba(34, 197, 94, 0.18);
  color: #4ade80;
}

.term-dir-sidebar.is-light .queue-status.st-done {
  color: #15803d;
}

.queue-status.st-error {
  background: rgba(239, 68, 68, 0.18);
  color: #f87171;
}

.filter-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--ts-border);
  flex-shrink: 0;
}

.filter-icon {
  color: var(--ts-muted);
  flex-shrink: 0;
}

.filter-input {
  flex: 1;
  min-width: 0;
  border: none;
  outline: none;
  background: transparent;
  color: var(--ts-title);
  font-size: 11.5px;
}

.filter-input::placeholder {
  color: var(--ts-muted);
  opacity: 0.78;
}

.filter-clear {
  border: none;
  background: transparent;
  color: var(--ts-muted);
  font-size: 14px;
  line-height: 1;
  cursor: pointer;
  padding: 0 2px;
}

.entry-count {
  font-size: 10.5px;
  color: var(--ts-muted);
  flex-shrink: 0;
}

.entries-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
}

.state-box {
  padding: 26px 14px;
  text-align: center;
  color: var(--ts-muted);
  font-size: 11.5px;
  line-height: 1.5;
}

.state-box.is-error {
  color: #f87171;
}

.error-text {
  margin-bottom: 8px;
  word-break: break-word;
}

.retry-btn {
  height: 24px;
  padding: 0 10px;
  border-radius: 5px;
  border: 1px solid var(--ts-border);
  background: var(--ts-header-bg);
  color: var(--ts-title);
  font-size: 11px;
  cursor: pointer;
}

.entry-list {
  display: flex;
  flex-direction: column;
  padding: 4px 6px 10px;
  gap: 1px;
}

.entry-row {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 28px;
  padding: 3px 6px;
  border-radius: 6px;
  transition: background 0.1s ease;
}

.entry-row.is-dir {
  cursor: pointer;
}

.entry-row:hover {
  background: var(--ts-hover-bg);
}

.entry-icon {
  flex-shrink: 0;
}

.entry-icon.type-dir {
  color: #60a5fa;
}

.term-dir-sidebar.is-light .entry-icon.type-dir {
  color: #2563eb;
}

.entry-icon.type-link {
  color: #c084fc;
}

.entry-icon.type-file {
  color: var(--ts-muted);
}

.entry-main {
  flex: 1;
  min-width: 0;
}

.entry-name {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11.5px;
}

.entry-meta {
  font-size: 10.5px;
  color: var(--ts-muted);
  flex-shrink: 0;
  white-space: nowrap;
}

.entry-actions {
  display: none;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}

.entry-row:hover .entry-meta {
  display: none;
}

.entry-row:hover .entry-actions {
  display: inline-flex;
}

.row-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 20px;
  min-width: 20px;
  padding: 0 4px;
  border: 1px solid var(--ts-border);
  border-radius: 4px;
  background: var(--ts-header-bg);
  color: var(--ts-title);
  font-size: 10px;
  font-family: var(--font-mono);
  cursor: pointer;
}

.row-btn:hover {
  border-color: var(--ts-accent);
  color: var(--ts-accent);
}

.drag-overlay {
  position: absolute;
  inset: 6px;
  z-index: 20;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  border: 2px dashed var(--ts-accent);
  background: rgba(15, 23, 42, 0.86);
  backdrop-filter: blur(4px);
  pointer-events: none;
}

.term-dir-sidebar.is-light .drag-overlay {
  background: rgba(248, 250, 252, 0.9);
}

.drag-overlay-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 16px;
  text-align: center;
  color: var(--ts-accent);
}

.drag-overlay-title {
  font-size: 13px;
  font-weight: 600;
}

.drag-overlay-path {
  font-size: 11px;
  color: var(--ts-title);
  word-break: break-all;
}

.mono-val {
  font-family: var(--font-mono);
}
</style>
