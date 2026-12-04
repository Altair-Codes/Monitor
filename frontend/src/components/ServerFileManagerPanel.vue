<template>
  <section class="panel-section">
    <div class="panel-header file-panel-header">
      <div>
        <h1 class="panel-title">服务器文件管理</h1>
        <p class="panel-subtitle">
          直接读取服务器任意目录，支持文件上传、流式下载、在线预览、新建文件夹与双重确认安全删除
        </p>
      </div>
      <div class="view-controls">
        <el-button size="small" type="primary" class="apple-btn primary-btn" @click="openUploadModal">
          <AppIcon name="upload" :size="13" style="margin-right: 4px;" />
          上传文件
        </el-button>
        <el-button size="small" class="apple-btn" @click="openMkdirModal">
          + 新建文件夹
        </el-button>
        <el-button size="small" class="apple-btn" :loading="loading" @click="fetchDir">
          刷新
        </el-button>
      </div>
    </div>

    <!-- 快捷目录书签栏 -->
    <div class="bookmark-bar">
      <span class="bookmark-label">快捷目录</span>
      <button
        v-for="bm in quickBookmarks"
        :key="bm.path"
        type="button"
        class="bookmark-chip"
        :class="{ active: currentPath === bm.path }"
        @click="navigateTo(bm.path)"
      >
        <AppIcon name="folder" :size="12" />
        <span>{{ bm.label }}</span>
        <span class="bm-path mono-val">{{ settingsStore.maskPath(bm.path) }}</span>
      </button>
    </div>

    <!-- 路径导航与过滤工具栏 -->
    <div class="path-toolbar">
      <el-button
        size="small"
        class="apple-btn"
        :disabled="currentPath === '/'"
        title="返回上一级目录"
        @click="goParent"
      >
        ↑ 上一级
      </el-button>

      <div class="path-jump-box">
        <el-input
          v-model="pathInput"
          size="small"
          placeholder="输入服务器绝对路径，按回车直达，例如 /dataext/fastdfs/store_path/data"
          @keyup.enter="jumpToInputPath"
        >
          <template #prepend>路径</template>
          <template #append>
            <el-button @click="jumpToInputPath">前往</el-button>
          </template>
        </el-input>
      </div>

      <div class="filter-search-box">
        <SearchHistoryInput
          v-model="filterQuery"
          history-key="server_files"
          placeholder="过滤当前目录文件，多个用「、」分隔..."
        />
      </div>

      <label class="hidden-toggle">
        <el-switch v-model="showHidden" size="small" @change="fetchDir" />
        <span>显示隐藏文件</span>
      </label>
    </div>

    <!-- 面包屑导航 -->
    <div class="breadcrumb-bar">
      <button type="button" class="crumb-btn" :class="{ current: currentPath === '/' }" @click="navigateTo('/')">
        /
      </button>
      <template v-for="(seg, idx) in pathSegments" :key="idx">
        <span class="crumb-sep">/</span>
        <button
          type="button"
          class="crumb-btn"
          :class="{ current: idx === pathSegments.length - 1 }"
          @click="navigateTo('/' + pathSegments.slice(0, idx + 1).join('/'))"
        >
          {{ settingsStore.hideSensitive && idx >= 1 ? '•••' : seg }}
        </button>
      </template>
      <span class="entry-count tabular-nums">
        共 {{ filteredEntries.length }} 项{{ result?.truncated ? '（已截断前 500 项）' : '' }}
      </span>
    </div>

    <!-- 目录内容表格 -->
    <div class="surface-box table-wrap">
      <el-table
        :data="filteredEntries"
        v-loading="loading"
        stripe
        style="width: 100%;"
        empty-text="该目录为空或无匹配的文件/文件夹"
      >
        <el-table-column prop="name" label="名称" min-width="250" show-overflow-tooltip>
          <template #default="{ row }">
            <div class="file-name-cell">
              <AppIcon
                :name="row.type === 'dir' ? 'folder' : (row.type === 'link' ? 'arrow-right' : 'document')"
                :size="14"
                class="entry-icon"
                :class="row.type"
              />
              <span
                class="mono-val file-title-text"
                :class="{ clickable: row.type === 'dir' || isPreviewable(row) }"
                @click="handleRowPrimaryClick(row)"
              >
                {{ row.name }}
              </span>
              <span v-if="row.type === 'link' && row.linkTarget" class="link-target mono-val">
                -> {{ settingsStore.maskPath(row.linkTarget) }}
              </span>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="sizeHuman" label="大小" width="105">
          <template #default="{ row }">
            <span class="tabular-nums">{{ row.type === 'dir' ? '目录' : row.sizeHuman }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="mode" label="权限 / 属主" width="175" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono-val font-muted">{{ row.mode }} · {{ row.owner }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="modTimeStr" label="修改时间" width="168">
          <template #default="{ row }">
            <span class="tabular-nums">{{ row.modTimeStr }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="240" fixed="right">
          <template #default="{ row }">
            <div class="action-buttons">
              <template v-if="row.type === 'dir'">
                <el-button size="small" type="primary" plain @click="navigateTo(row.path)">
                  打开
                </el-button>
                <el-button size="small" plain @click="copyFullPath(row)">
                  路径
                </el-button>
                <el-button
                  size="small"
                  type="danger"
                  plain
                  :disabled="!row.canDelete"
                  :title="row.canDelete ? '双重确认删除该目录' : '系统保护：禁止直接删除一级根目录'"
                  @click="triggerDoubleConfirmDelete(row)"
                >
                  删除
                </el-button>
              </template>
              <template v-else>
                <el-button v-if="isPreviewable(row)" size="small" plain @click="handlePreviewFile(row)">
                  预览
                </el-button>
                <el-button
                  size="small"
                  type="primary"
                  plain
                  :loading="downloadingPath === row.path"
                  @click="handleDownloadFile(row)"
                >
                  下载
                </el-button>
                <el-button
                  size="small"
                  type="danger"
                  plain
                  :disabled="!row.canDelete"
                  :title="row.canDelete ? '双重确认删除该文件' : '系统保护'"
                  @click="triggerDoubleConfirmDelete(row)"
                >
                  删除
                </el-button>
              </template>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- 上传文件弹窗 -->
    <el-dialog v-model="showUploadDialog" title="上传文件到服务器当前目录" width="560px" destroy-on-close>
      <div class="upload-target-row">
        <span class="lbl">目标目录：</span>
        <span class="mono-val val">{{ settingsStore.maskPath(currentPath) }}</span>
      </div>

      <div
        class="upload-dropzone"
        :class="{ over: isDragOver }"
        @dragover.prevent="isDragOver = true"
        @dragleave.prevent="isDragOver = false"
        @drop.prevent="handleFileDrop"
        @click="triggerFilePicker"
      >
        <input ref="fileInputRef" type="file" multiple class="hidden-file-input" @change="handleFileChosen" />
        <AppIcon name="upload" :size="28" class="drop-icon" />
        <div class="drop-title">点击选择文件，或将本地文件拖拽到此处</div>
        <div class="drop-sub">支持同时上传多个文件（通过 SSH 通道直接写入远端）</div>
      </div>

      <div v-if="uploadQueue.length > 0" class="upload-queue-list">
        <div v-for="(item, idx) in uploadQueue" :key="item.file.name + idx" class="queue-item">
          <div class="q-left min-w-0-safe">
            <span class="mono-val q-name">{{ item.file.name }}</span>
            <span class="q-size tabular-nums">{{ formatLocalBytes(item.file.size) }}</span>
          </div>
          <div class="q-right">
            <span v-if="item.status === 'pending'" class="pill-gray">待上传</span>
            <span v-else-if="item.status === 'uploading'" class="pill-warn">上传中...</span>
            <span v-else-if="item.status === 'done'" class="pill-ok">已完成</span>
            <span v-else class="pill-danger" :title="item.error">失败: {{ item.error }}</span>
            <el-button
              v-if="item.status !== 'uploading' && !uploading"
              link
              type="danger"
              size="small"
              @click="uploadQueue.splice(idx, 1)"
            >
              移除
            </el-button>
          </div>
        </div>
      </div>

      <div class="upload-options-row">
        <el-checkbox v-model="uploadOverwrite">若远端存在同名文件则直接覆盖</el-checkbox>
      </div>

      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="uploading" @click="showUploadDialog = false">关闭</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="uploading"
            :disabled="uploadQueue.filter(i => i.status !== 'done').length === 0"
            @click="executeUploadQueue"
          >
            开始上传 ({{ uploadQueue.filter(i => i.status !== 'done').length }})
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 新建文件夹弹窗 -->
    <el-dialog v-model="showMkdirDialog" title="在当前目录新建文件夹" width="460px" destroy-on-close>
      <el-form label-width="90px">
        <el-form-item label="父目录">
          <span class="mono-val">{{ settingsStore.maskPath(currentPath) }}</span>
        </el-form-item>
        <el-form-item label="文件夹名称" required>
          <el-input
            v-model="newDirName"
            placeholder="例如 backup-2026"
            clearable
            @keyup.enter="executeMkdir"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="creatingDir" @click="showMkdirDialog = false">取消</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="creatingDir"
            :disabled="!newDirName.trim()"
            @click="executeMkdir"
          >
            确认创建
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 在线预览弹窗 -->
    <el-dialog
      v-model="showPreviewDialog"
      :title="`文件预览: ${previewItem?.name || ''}`"
      width="760px"
      destroy-on-close
      @closed="cleanupPreview"
    >
      <div v-loading="previewLoading" class="preview-body">
        <div v-if="previewError" class="preview-error">{{ previewError }}</div>
        <div v-else-if="previewKind === 'image' && previewBlobUrl" class="preview-image-wrap">
          <img :src="previewBlobUrl" :alt="previewItem?.name" class="preview-image" />
        </div>
        <pre v-else-if="previewKind === 'text'" class="preview-text-code">{{ previewText }}</pre>
      </div>
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" @click="showPreviewDialog = false">关闭</el-button>
          <el-button
            v-if="previewItem"
            type="primary"
            class="apple-btn primary-btn"
            :loading="downloadingPath === previewItem.path"
            @click="handleDownloadFile(previewItem)"
          >
            下载到本地
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 删除双重确认弹窗 -->
    <ConfirmDialog
      v-model="showDeleteConfirm"
      :title="deleteTarget?.type === 'dir' ? '删除服务器目录（双重确认）' : '删除服务器文件（双重确认）'"
      :action-type="deleteTarget?.type === 'dir' ? 'delete_dir' : 'delete_file'"
      :target-name="deleteTarget?.name || ''"
      :confirm-keyword="deleteTarget?.name || ''"
      :is-dangerous="true"
      :require-double-confirm="true"
      :loading="deleting"
      :message="deleteTarget ? `完整路径: ${settingsStore.maskPath(deleteTarget.path)}` : ''"
      :extra-warning="deleteTarget?.type === 'dir'
        ? '警告：将递归删除该目录及其下全部子文件和子目录，删除后无法从回收站恢复！'
        : '警告：将永久删除该远端文件，删除后无法撤销！'"
      @confirm="executeConfirmedDelete"
    />
  </section>
</template>

<script setup lang="ts">
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import AppIcon from './AppIcon.vue'
import SearchHistoryInput from './SearchHistoryInput.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import { useSettingsStore } from '../store/settings'
import { parseSearchTerms, matchesAnyTerm } from '../utils/searchMatcher'
import {
  AttachmentPath,
  ServerFileEntry,
  ServerFileListResult,
  listServerFiles,
  fetchServerFileBlob,
  uploadServerFile,
  createServerDir,
  deleteServerPath
} from '../api'

const props = defineProps<{
  serverId: string
  attachmentPaths?: AttachmentPath[]
  backupPaths?: string[]
}>()

const settingsStore = useSettingsStore()

const currentPath = ref('/')
const pathInput = ref('/')
const showHidden = ref(false)
const filterQuery = ref('')
const loading = ref(false)
const result = ref<ServerFileListResult | null>(null)
const downloadingPath = ref('')

// 上传
const showUploadDialog = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)
const isDragOver = ref(false)
const uploadOverwrite = ref(false)
const uploading = ref(false)
const uploadQueue = ref<Array<{ file: File; status: 'pending' | 'uploading' | 'done' | 'error'; error?: string }>>([])

// 新建文件夹
const showMkdirDialog = ref(false)
const newDirName = ref('')
const creatingDir = ref(false)

// 预览
const showPreviewDialog = ref(false)
const previewLoading = ref(false)
const previewError = ref('')
const previewItem = ref<ServerFileEntry | null>(null)
const previewKind = ref<'image' | 'text'>('text')
const previewBlobUrl = ref('')
const previewText = ref('')

// 双重确认删除
const showDeleteConfirm = ref(false)
const deleting = ref(false)
const deleteTarget = ref<ServerFileEntry | null>(null)

const quickBookmarks = computed(() => {
  const seen = new Set<string>()
  const list: Array<{ label: string; path: string }> = []
  const add = (label: string, rawPath: string) => {
    const clean = rawPath === '/' ? '/' : rawPath.trim().replace(/\/+$/, '')
    if (!clean || !clean.startsWith('/') || seen.has(clean)) return
    seen.add(clean)
    list.push({ label, path: clean })
  }

  add('根目录', '/')
  add('挂载盘', '/mnt')
  add('宝塔目录', '/www/server')
  for (const ap of props.attachmentPaths || []) {
    if (ap.path) add(ap.name || '附件目录', ap.path)
  }
  for (const bp of props.backupPaths || []) {
    if (bp) add('备份目录', bp)
  }
  add('应用目录', '/opt')
  add('数据盘', '/data')
  add('Nginx配置', '/etc/nginx')
  add('系统日志', '/var/log')
  return list
})

const pathSegments = computed(() => {
  return currentPath.value.split('/').filter(Boolean)
})

const filteredEntries = computed(() => {
  const entries = result.value?.entries || []
  const terms = parseSearchTerms(filterQuery.value)
  if (terms.length === 0) return entries
  return entries.filter(e => matchesAnyTerm([e.name, e.owner, e.linkTarget], terms))
})

const IMAGE_EXTS = new Set(['.jpg', '.jpeg', '.png', '.gif', '.webp', '.svg', '.bmp'])
const TEXT_EXTS = new Set(['.txt', '.log', '.json', '.xml', '.yml', '.yaml', '.md', '.csv', '.conf', '.ini', '.properties', '.sh', '.env'])

const isPreviewable = (item: ServerFileEntry) => {
  if (item.type !== 'file') return false
  return IMAGE_EXTS.has((item.ext || '').toLowerCase()) || TEXT_EXTS.has((item.ext || '').toLowerCase())
}

const fetchDir = async () => {
  if (!props.serverId) return
  loading.value = true
  try {
    const res: any = await listServerFiles(props.serverId, {
      path: currentPath.value,
      showHidden: showHidden.value,
      limit: 500
    })
    result.value = res.data || null
    if (res.data?.path) {
      currentPath.value = res.data.path
      pathInput.value = res.data.path
    }
  } catch (err: any) {
    ElMessage.error(`读取目录失败: ${err.message}`)
  } finally {
    loading.value = false
  }
}

const navigateTo = (target: string) => {
  const clean = target.trim() || '/'
  currentPath.value = clean === '/' ? '/' : clean.replace(/\/+$/, '')
  pathInput.value = currentPath.value
  filterQuery.value = ''
  fetchDir()
}

const goParent = () => {
  if (result.value?.parentPath) {
    navigateTo(result.value.parentPath)
  } else {
    navigateTo('/')
  }
}

const jumpToInputPath = () => {
  const raw = pathInput.value.trim()
  if (!raw.startsWith('/')) {
    ElMessage.warning('请输入以 / 开头的绝对路径')
    return
  }
  navigateTo(raw)
}

const handleRowPrimaryClick = (row: ServerFileEntry) => {
  if (row.type === 'dir') {
    navigateTo(row.path)
  } else if (isPreviewable(row)) {
    handlePreviewFile(row)
  }
}

const copyFullPath = async (row: ServerFileEntry) => {
  const txt = settingsStore.hideSensitive ? row.name : row.path
  try {
    await navigator.clipboard.writeText(txt)
    ElMessage.success('已复制路径')
  } catch {
    ElMessage.warning('复制失败')
  }
}

const handleDownloadFile = async (row: ServerFileEntry) => {
  if (!props.serverId) return
  downloadingPath.value = row.path
  try {
    const { blob, filename } = await fetchServerFileBlob(props.serverId, row.path, false)
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = filename || row.name
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    ElMessage.success(`已下载: ${filename || row.name}`)
  } catch (err: any) {
    ElMessage.error(`下载失败: ${err.message}`)
  } finally {
    downloadingPath.value = ''
  }
}

const cleanupPreview = () => {
  if (previewBlobUrl.value) {
    URL.revokeObjectURL(previewBlobUrl.value)
    previewBlobUrl.value = ''
  }
  previewText.value = ''
  previewError.value = ''
}

const handlePreviewFile = async (row: ServerFileEntry) => {
  if (row.sizeBytes > 15 * 1024 * 1024) {
    ElMessage.warning('文件超过 15MB，建议直接下载到本地查看')
    return
  }
  cleanupPreview()
  previewItem.value = row
  previewKind.value = IMAGE_EXTS.has((row.ext || '').toLowerCase()) ? 'image' : 'text'
  showPreviewDialog.value = true
  previewLoading.value = true
  try {
    const { blob } = await fetchServerFileBlob(props.serverId, row.path, true)
    if (previewKind.value === 'image') {
      previewBlobUrl.value = URL.createObjectURL(blob)
    } else {
      const txt = await blob.text()
      previewText.value = txt.length > 100000
        ? `${txt.slice(0, 100000)}\n\n... [文本过长已截断显示前 10 万字符，请下载查看完整文件]`
        : txt
    }
  } catch (err: any) {
    previewError.value = err.message || '预览失败'
  } finally {
    previewLoading.value = false
  }
}

// 上传交互
const openUploadModal = () => {
  uploadQueue.value = []
  uploadOverwrite.value = false
  showUploadDialog.value = true
}

const triggerFilePicker = () => {
  fileInputRef.value?.click()
}

const enqueueFiles = (files: FileList | null) => {
  if (!files) return
  for (const f of Array.from(files)) {
    uploadQueue.value.push({ file: f, status: 'pending' })
  }
}

const handleFileChosen = (e: Event) => {
  const input = e.target as HTMLInputElement
  enqueueFiles(input.files)
  input.value = ''
}

const handleFileDrop = (e: DragEvent) => {
  isDragOver.value = false
  enqueueFiles(e.dataTransfer?.files || null)
}

const executeUploadQueue = async () => {
  if (uploading.value) return
  uploading.value = true
  let successCount = 0
  for (const item of uploadQueue.value) {
    if (item.status === 'done') continue
    item.status = 'uploading'
    item.error = ''
    try {
      await uploadServerFile(props.serverId, currentPath.value, item.file, uploadOverwrite.value)
      item.status = 'done'
      successCount++
    } catch (err: any) {
      item.status = 'error'
      item.error = err.message
    }
  }
  uploading.value = false
  if (successCount > 0) {
    ElMessage.success(`成功上传 ${successCount} 个文件`)
    await fetchDir()
  }
}

// 新建文件夹
const openMkdirModal = () => {
  newDirName.value = ''
  showMkdirDialog.value = true
}

const executeMkdir = async () => {
  const name = newDirName.value.trim()
  if (!name || creatingDir.value) return
  creatingDir.value = true
  try {
    await createServerDir(props.serverId, currentPath.value, name)
    ElMessage.success(`已创建目录 [${name}]`)
    showMkdirDialog.value = false
    await fetchDir()
  } catch (err: any) {
    ElMessage.error(`创建目录失败: ${err.message}`)
  } finally {
    creatingDir.value = false
  }
}

// 双重确认删除
const triggerDoubleConfirmDelete = (row: ServerFileEntry) => {
  if (!row.canDelete) {
    ElMessage.warning('系统安全保护：禁止直接删除根目录或一级顶层目录')
    return
  }
  deleteTarget.value = row
  showDeleteConfirm.value = true
}

const executeConfirmedDelete = async () => {
  if (!deleteTarget.value) return
  deleting.value = true
  try {
    await deleteServerPath(props.serverId, deleteTarget.value.path, deleteTarget.value.name)
    ElMessage.success(`已安全删除: ${deleteTarget.value.name}`)
    showDeleteConfirm.value = false
    deleteTarget.value = null
    await fetchDir()
  } catch (err: any) {
    ElMessage.error(`删除失败: ${err.message}`)
  } finally {
    deleting.value = false
  }
}

const formatLocalBytes = (bytes: number) => {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(2)} MB`
  return `${(bytes / 1024 / 1024 / 1024).toFixed(2)} GB`
}

watch(
  () => props.serverId,
  () => {
    const defaultStart = '/'
    currentPath.value = defaultStart
    pathInput.value = defaultStart
    fetchDir()
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  cleanupPreview()
})

defineExpose({ refresh: fetchDir })
</script>

<style scoped>
.panel-section {
  width: 100%;
  min-width: 0;
  box-sizing: border-box;
}

.file-panel-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  flex-wrap: wrap;
}

.file-panel-header > div:first-child {
  flex: 1;
  min-width: 240px;
}

.table-wrap {
  width: 100%;
  max-width: 100%;
  overflow-x: auto;
}

.view-controls {
  display: flex;
  align-items: center;
  gap: 8px;
}

.bookmark-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}

.bookmark-label {
  font-size: 12px;
  color: var(--ink-muted);
  font-weight: 500;
}

.bookmark-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: all 0.14s ease;
}

.bookmark-chip:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.bookmark-chip.active {
  background: var(--accent-soft, rgba(0, 113, 227, 0.1));
  border-color: var(--accent-primary);
  color: var(--accent-primary);
  font-weight: 600;
}

.bm-path {
  font-size: 11px;
  opacity: 0.72;
}

.path-toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}

.path-jump-box {
  flex: 1 1 260px;
  min-width: 200px;
}

.filter-search-box {
  flex: 0 1 260px;
  min-width: 180px;
  max-width: 320px;
}

.hidden-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--ink-secondary);
  cursor: pointer;
}

.breadcrumb-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 7px 12px;
  margin-bottom: 12px;
}

.crumb-btn {
  border: none;
  background: transparent;
  color: var(--accent-primary);
  font-family: var(--font-mono);
  font-size: 12.5px;
  padding: 2px 6px;
  border-radius: 4px;
  cursor: pointer;
}

.crumb-btn:hover {
  background: var(--bg-subtle);
}

.crumb-btn.current {
  color: var(--ink-primary);
  font-weight: 600;
}

.crumb-sep {
  color: var(--ink-muted);
  font-size: 12px;
}

.entry-count {
  margin-left: auto;
  font-size: 12px;
  color: var(--ink-muted);
}

.file-name-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.entry-icon {
  flex-shrink: 0;
  color: var(--ink-muted);
}

.entry-icon.dir {
  color: var(--accent-primary);
}

.file-title-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.file-title-text.clickable {
  color: var(--accent-primary);
  cursor: pointer;
}

.file-title-text.clickable:hover {
  text-decoration: underline;
}

.link-target {
  font-size: 11px;
  color: var(--ink-muted);
}

.action-buttons {
  display: flex;
  align-items: center;
  gap: 6px;
}

.upload-target-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
  font-size: 12.5px;
}

.upload-target-row .lbl {
  color: var(--ink-muted);
}

.upload-target-row .val {
  color: var(--ink-primary);
  font-weight: 600;
}

.upload-dropzone {
  border: 1.5px dashed var(--border-strong);
  border-radius: var(--radius-lg);
  padding: 28px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  background: var(--bg-subtle);
  transition: all 0.15s ease;
}

.upload-dropzone:hover,
.upload-dropzone.over {
  border-color: var(--accent-primary);
  background: var(--accent-soft, rgba(0, 113, 227, 0.06));
}

.hidden-file-input {
  display: none;
}

.drop-icon {
  color: var(--accent-primary);
}

.drop-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--ink-primary);
}

.drop-sub {
  font-size: 12px;
  color: var(--ink-muted);
}

.upload-queue-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 12px;
  max-height: 190px;
  overflow-y: auto;
}

.queue-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 10px;
  background: var(--bg-subtle);
  border-radius: var(--radius-sm);
  font-size: 12px;
}

.q-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
}

.q-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.q-size {
  color: var(--ink-muted);
  flex-shrink: 0;
}

.q-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.pill-danger {
  font-size: 11px;
  padding: 2px 7px;
  border-radius: var(--radius-pill);
  background: var(--status-danger-bg, rgba(217, 56, 41, 0.1));
  color: var(--status-danger, #d93829);
}

.upload-options-row {
  margin-top: 12px;
}

.preview-body {
  min-height: 220px;
  max-height: 65vh;
  overflow: auto;
}

.preview-error {
  color: var(--status-danger);
  padding: 24px;
  text-align: center;
}

.preview-image-wrap {
  display: flex;
  justify-content: center;
  align-items: center;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 16px;
}

.preview-image {
  max-width: 100%;
  max-height: 60vh;
  object-fit: contain;
  border-radius: 6px;
}

.preview-text-code {
  margin: 0;
  padding: 14px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
