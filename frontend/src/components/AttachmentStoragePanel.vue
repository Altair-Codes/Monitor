<template>
  <section class="panel-section">
    <div class="panel-header attachment-header">
      <div>
        <h1 class="panel-title">附件存储管理</h1>
        <p class="panel-subtitle">
          配置固定附件根目录后直接展开浏览与检索（切换页面不丢失状态），目录占用与最近新增按需手动统计，避免大目录耗时等待
        </p>
      </div>
      <div class="view-controls">
        <DownloadDirControl />
        <el-button size="small" class="apple-btn" @click="openPathConfigDialog">
          <AppIcon name="sliders" :size="13" style="margin-right: 4px;" />
          配置附件目录 ({{ normalizedPaths.length }})
        </el-button>
        <el-button
          v-if="normalizedPaths.length > 0"
          size="small"
          class="apple-btn"
          :loading="browseLoading"
          title="重新读取当前展开目录内容"
          @click="fetchBrowse"
        >
          刷新目录
        </el-button>
        <el-button
          v-if="normalizedPaths.length > 0"
          size="small"
          class="apple-btn"
          :loading="overviewLoading"
          title="手动统计所有配置目录的磁盘占用、文件数及近 24 小时新增（FastDFS 等大目录按需点击）"
          @click="fetchOverview"
        >
          {{ overviewReport ? '重新统计占用' : '手动统计占用' }}
        </el-button>
      </div>
    </div>

    <!-- 未配置附件目录引导卡片 -->
    <div v-if="normalizedPaths.length === 0" class="empty-guide-card">
      <div class="empty-guide-icon">
        <AppIcon name="folder" :size="36" />
      </div>
      <div class="empty-guide-title">该服务器尚未配置附件存储目录</div>
      <div class="empty-guide-desc">
        每台服务器的附件存放路径各不相同（例如 <code>/data/attachments/</code>），配置后即可在此查看目录容量、近 24 小时新增附件并检索下载。
      </div>
      <el-button type="primary" class="apple-btn primary-btn" @click="openPathConfigDialog">
        立即配置本机附件目录
      </el-button>
    </div>

    <template v-else>
      <!-- 各附件目录快捷卡片（默认直接进入展开，占用统计按需手动触发） -->
      <div class="dir-cards-grid">
        <div
          v-for="dir in overviewDirs"
          :key="dir.path"
          class="dir-stat-card"
          :class="{ active: workMode === 'browse' && selectedRoot === dir.path, missing: overviewReport && dir.exists === false }"
          @click="enterBrowseRoot(dir.path)"
        >
          <div class="dir-card-top">
            <div class="dir-name-box min-w-0-safe">
              <AppIcon name="folder" :size="15" class="dir-icon" />
              <span class="dir-name">{{ dir.name }}</span>
            </div>
            <span v-if="overviewReport && !dir.exists" class="pill-warn">目录不存在</span>
            <span v-else-if="overviewReport" class="pill-ok tabular-nums">
              近24h +{{ dir.recent24hCount }}
            </span>
            <button
              v-else
              type="button"
              class="card-stat-trigger"
              :disabled="overviewLoading"
              title="按需手动扫描目录占用、文件数与近24h新增"
              @click.stop="fetchOverview"
            >
              {{ overviewLoading ? '统计中...' : '统计占用' }}
            </button>
          </div>

          <div class="dir-path mono-val" :title="settingsStore.hideSensitive ? '' : dir.path">
            {{ settingsStore.maskPath(dir.path) }}
          </div>

          <div class="dir-metrics-row tabular-nums">
            <div class="dir-metric">
              <span class="k">目录占用</span>
              <span class="v">
                {{ overviewReport ? (dir.sizeTimedOut ? `${dir.sizeHuman}+` : dir.sizeHuman) : '未统计' }}
              </span>
            </div>
            <div class="dir-metric">
              <span class="k">文件数</span>
              <span class="v">{{ overviewReport ? dir.fileCount.toLocaleString() : '按需查看' }}</span>
            </div>
            <div class="dir-metric">
              <span class="k">磁盘分区</span>
              <span class="v">
                {{ overviewReport && dir.diskTotalBytes > 0 ? `${dir.diskUsagePercent.toFixed(1)}%` : '—' }}
              </span>
            </div>
          </div>

          <div v-if="overviewReport && dir.diskTotalBytes > 0" class="dir-disk-bar">
            <div class="disk-bar-track">
              <div
                class="disk-bar-fill"
                :class="{ danger: dir.diskUsagePercent >= 85, warn: dir.diskUsagePercent >= 70 && dir.diskUsagePercent < 85 }"
                :style="{ width: `${Math.min(dir.diskUsagePercent, 100)}%` }"
              />
            </div>
            <span class="disk-mount mono-val">{{ settingsStore.maskPath(dir.mountPoint) }}</span>
          </div>
        </div>
      </div>

      <!-- 双模式切换工具栏：默认目录浏览与检索 / 按需最近新增 -->
      <div class="action-bar attachment-toolbar">
        <div class="segmented-control">
          <button
            type="button"
            class="seg-btn"
            :class="{ active: workMode === 'browse' }"
            @click="switchToBrowseMode"
          >
            目录浏览与检索
          </button>
          <button
            type="button"
            class="seg-btn"
            :class="{ active: workMode === 'recent' }"
            @click="workMode = 'recent'"
          >
            最近新增附件{{ overviewReport ? ` (${overviewReport.recentFiles?.length || 0})` : '' }}
          </button>
        </div>

        <template v-if="workMode === 'browse'">
          <el-select
            v-if="normalizedPaths.length > 1"
            v-model="selectedRoot"
            size="small"
            style="width: 220px;"
            @change="handleRootChanged"
          >
            <el-option
              v-for="ap in normalizedPaths"
              :key="ap.path"
              :label="`${ap.name || ap.path} (${settingsStore.maskPath(ap.path)})`"
              :value="ap.path"
            />
          </el-select>

          <div class="browse-search-box">
            <SearchHistoryInput
              v-model="searchQuery"
              history-key="attachments"
              placeholder="输入文件名或 FastDFS 路径（如 group1/M00/00/02/xxx），多个用「、」分隔..."
              @select="triggerBrowseSearch"
              @keyup.enter="triggerBrowseSearch"
            />
          </div>

          <div class="view-controls">
            <el-button size="small" type="primary" class="apple-btn primary-btn" :loading="browseLoading" @click="triggerBrowseSearch">
              检索
            </el-button>
            <el-button
              v-if="currentBrowseFullDir"
              size="small"
              class="apple-btn"
              @click="openUploadModal"
            >
              <AppIcon name="upload" :size="13" style="margin-right: 4px;" />
              上传至此目录
            </el-button>
            <el-button
              v-if="searchQuery.trim() || currentSubPath"
              size="small"
              class="apple-btn"
              @click="resetToRootBrowse"
            >
              返回根目录
            </el-button>
          </div>
        </template>

        <div v-else class="view-controls">
          <span v-if="overviewReport" class="summary-pill tabular-nums">
            合计 {{ overviewReport.totalFiles.toLocaleString() }} 个文件 · 总计 {{ overviewReport.totalSizeHuman }}
          </span>
        </div>
      </div>

      <!-- 模式 1：最近新增附件（手动按需统计） -->
      <div v-if="workMode === 'recent'" class="surface-box table-wrap att-table-wrap">
        <div v-if="!overviewReport && !overviewLoading" class="manual-scan-guide">
          <div class="manual-scan-title">已关闭进入时自动全局统计</div>
          <div class="manual-scan-desc">
            为避免 FastDFS 等百万级子目录反复阻塞耗时，切换页面与进入时仅直开目录浏览；如需查看近 24 小时新增附件或目录总占用，请点击手动扫描。
          </div>
          <el-button type="primary" size="small" class="apple-btn primary-btn" @click="fetchOverview">
            立即手动扫描统计
          </el-button>
        </div>
        <el-table
          v-else
          :data="overviewReport?.recentFiles || []"
          height="100%"
          v-loading="overviewLoading"
          stripe
          style="width: 100%;"
          empty-text="最近扫描深度内暂无附件文件，可切换「目录浏览与检索」按 FastDFS 路径精确查找"
        >
          <el-table-column prop="name" label="文件名" min-width="230" show-overflow-tooltip>
            <template #default="{ row }">
              <div class="file-name-cell">
                <span
                  class="mono-val file-title-text"
                  :class="{ clickable: isPreviewable(row) }"
                  @click="isPreviewable(row) && handlePreviewFile(row)"
                >
                  {{ row.name }}
                </span>
                <span v-if="row.isToday" class="pill-ok">今日</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column prop="relPath" label="相对路径" min-width="220" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono-val font-muted">{{ settingsStore.maskPath(row.relPath) }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="rootPath" label="所属目录" min-width="170" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="pill-gray mono-val">{{ settingsStore.maskPath(row.rootPath) }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="sizeHuman" label="大小" width="112">
            <template #default="{ row }">
              <span class="tabular-nums metric-nowrap">{{ row.sizeHuman }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="modTimeStr" label="修改时间" width="174">
            <template #default="{ row }">
              <span class="tabular-nums metric-nowrap">{{ row.modTimeStr }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="ageHuman" label="时效" width="98" />
          <el-table-column label="操作" width="210" fixed="right">
            <template #default="{ row }">
              <div class="action-buttons">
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
                <el-button size="small" plain @click="jumpToContainingDir(row)">
                  目录
                </el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- 模式 2：目录浏览与检索 -->
      <div v-else class="browse-panel">
        <!-- 面包屑路径条 -->
        <div class="breadcrumb-bar">
          <button type="button" class="crumb-btn" @click="navigateSubPath('')">
            <AppIcon name="folder" :size="13" />
            <span>{{ settingsStore.maskPath(selectedRoot) }}</span>
          </button>
          <template v-for="(seg, idx) in subPathSegments" :key="idx">
            <span class="crumb-sep">/</span>
            <button
              type="button"
              class="crumb-btn"
              :class="{ current: idx === subPathSegments.length - 1 && !activeQueryText }"
              @click="navigateSubPath(subPathSegments.slice(0, idx + 1).join('/'))"
            >
              {{ seg }}
            </button>
          </template>
          <button
            v-if="currentBrowseFullDir"
            type="button"
            class="crumb-copy-btn"
            :class="{ copied: copiedCurrentDir }"
            :title="`复制当前目录路径：${settingsStore.maskPath(currentBrowseFullDir)}`"
            @click="copyCurrentDirPath"
          >
            <AppIcon :name="copiedCurrentDir ? 'check' : 'copy'" :size="12" />
            <span>{{ copiedCurrentDir ? '已复制' : '复制当前目录' }}</span>
          </button>
          <span v-if="activeQueryText" class="query-badge">
            检索条件: {{ activeQueryText }}
          </span>
          <span v-if="browseResult?.truncated" class="truncated-hint">
            已截断显示前 {{ browseResult.items.length }} 项，建议补充路径或关键词缩小范围
          </span>
        </div>

        <div class="surface-box table-wrap att-table-wrap">
          <el-table
            :data="browseResult?.items || []"
            height="100%"
            v-loading="browseLoading"
            stripe
            style="width: 100%;"
            empty-text="当前目录或筛选条件下无匹配项"
          >
            <el-table-column prop="name" label="名称" min-width="250" show-overflow-tooltip>
              <template #default="{ row }">
                <div class="file-name-cell">
                  <AppIcon :name="row.type === 'dir' ? 'folder' : 'document'" :size="14" class="entry-icon" :class="row.type" />
                  <span
                    class="mono-val file-title-text"
                    :class="{ clickable: row.type === 'dir' || isPreviewable(row) }"
                    @click="handleEntryClick(row)"
                  >
                    {{ row.name }}
                  </span>
                  <span v-if="row.isToday && row.type === 'file'" class="pill-ok">今日</span>
                </div>
              </template>
            </el-table-column>
            <el-table-column prop="relPath" label="相对路径" min-width="220" show-overflow-tooltip>
              <template #default="{ row }">
                <span class="mono-val font-muted">{{ settingsStore.maskPath(row.relPath) }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="sizeHuman" label="大小" width="112">
              <template #default="{ row }">
                <span class="tabular-nums metric-nowrap">{{ row.type === 'dir' ? '目录' : row.sizeHuman }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="modTimeStr" label="修改时间" width="174">
              <template #default="{ row }">
                <span class="tabular-nums metric-nowrap">{{ row.modTimeStr }}</span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="268" fixed="right">
              <template #default="{ row }">
                <div class="action-buttons">
                  <template v-if="row.type === 'dir'">
                    <el-button size="small" type="primary" plain @click="navigateSubPath(row.relPath)">
                      打开目录
                    </el-button>
                    <el-button
                      size="small"
                      type="primary"
                      plain
                      :loading="downloadingPath === row.path"
                      title="打包下载目录 (.zip)"
                      @click="handleDownloadDir(row)"
                    >
                      下载
                    </el-button>
                    <el-button
                      size="small"
                      type="danger"
                      plain
                      :disabled="!isDeletablePath(row.path)"
                      @click="triggerDeleteConfirm(row)"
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
                    <el-button size="small" plain @click="copyRelPath(row)">
                      路径
                    </el-button>
                    <el-button
                      size="small"
                      type="danger"
                      plain
                      :disabled="!isDeletablePath(row.path)"
                      @click="triggerDeleteConfirm(row)"
                    >
                      删除
                    </el-button>
                  </template>
                </div>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </div>
    </template>

    <!-- 快捷配置附件存储目录弹窗 -->
    <el-dialog v-model="showConfigDialog" title="配置当前服务器附件存储目录" width="620px" destroy-on-close>
      <div class="config-dialog-tip">
        支持每台服务器独立配置多个附件存放目录，例如业务文件或共享存储目录 <code>/data/attachments/</code>。
      </div>

      <div class="editing-paths-list">
        <div v-for="(item, idx) in editingPaths" :key="idx" class="editing-path-row">
          <el-input
            v-model="item.name"
            size="small"
            placeholder="目录别名（可选，如 附件主目录）"
            style="width: 190px;"
          />
          <el-input
            v-model="item.path"
            size="small"
            placeholder="绝对路径，例如 /data/attachments/"
            style="flex: 1;"
          />
          <el-button size="small" type="danger" plain @click="editingPaths.splice(idx, 1)">
            移除
          </el-button>
        </div>
        <div v-if="editingPaths.length === 0" class="empty-editing-hint">
          暂无配置项，请点击下方按钮添加目录。
        </div>
      </div>

      <div class="quick-add-bar">
        <el-button size="small" plain @click="editingPaths.push({ name: '', path: '' })">
          + 新增一行目录
        </el-button>
        <el-button size="small" type="primary" plain @click="quickAddDefaultPath">
          + 填入常用附件路径 (/data/attachments)
        </el-button>
      </div>

      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="savingPaths" @click="showConfigDialog = false">取消</el-button>
          <el-button type="primary" class="apple-btn primary-btn" :loading="savingPaths" @click="saveEditedPaths">
            保存并刷新
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 附件统一大屏在线预览弹窗 -->
    <FilePreviewDialog
      v-model="showPreviewDialog"
      :file-name="previewItem?.name || ''"
      :file-ext="previewItem?.ext || ''"
      :size-human="previewItem?.sizeHuman || ''"
      :loading="previewLoading"
      :downloading="Boolean(previewItem && downloadingPath === previewItem.path)"
      :error="previewError"
      :blob-url="previewBlobUrl"
      :raw-text="previewText"
      :encoding="previewEncoding"
      :text-truncated="previewTruncated"
      :office-data="previewOfficeData"
      @download="previewItem && handleDownloadFile(previewItem)"
      @closed="cleanupPreview"
    />

    <!-- 上传附件到当前浏览目录 -->
    <el-dialog v-model="showUploadDialog" title="上传文件到当前附件目录" width="560px" destroy-on-close>
      <div
        class="upload-dialog-body"
        @dragenter.prevent.stop="handleAttachDragEnter"
        @dragover.prevent.stop="handleAttachDragOver"
        @dragleave.prevent.stop="handleAttachDragLeave"
        @drop.prevent.stop="handleAttachDrop"
      >
        <div class="upload-target-row">
          <span class="lbl">目标目录：</span>
          <span class="mono-val val">{{ settingsStore.maskPath(currentBrowseFullDir) }}</span>
        </div>

        <div
          class="upload-dropzone"
          :class="{ over: attachDragOver }"
          @click="triggerAttachFilePicker"
        >
          <input
            ref="attachFileInputRef"
            type="file"
            multiple
            class="hidden-file-input"
            @change="handleAttachFilesChosen"
          />
          <AppIcon name="upload" :size="28" class="drop-icon" />
          <div class="drop-title">点击选择文件，或将本地文件拖拽到此处</div>
          <div class="drop-sub">支持同时上传多个文件（通过 SSH 通道直接写入当前附件目录）</div>
        </div>

        <div v-if="attachUploadQueue.length > 0" class="upload-queue-list">
          <div v-for="(item, idx) in attachUploadQueue" :key="item.id" class="queue-item">
            <div class="q-left min-w-0-safe">
              <span class="mono-val q-name" :title="item.name">{{ item.name }}</span>
              <span class="q-size tabular-nums">{{ formatLocalBytes(item.size) }}</span>
            </div>
            <div class="q-right">
              <span v-if="item.status === 'pending'" class="pill-gray">待上传</span>
              <span v-else-if="item.status === 'uploading'" class="pill-warn">上传中...</span>
              <span v-else-if="item.status === 'done'" class="pill-ok">已完成</span>
              <span v-else class="pill-danger" :title="item.error">失败: {{ item.error }}</span>
              <el-button
                v-if="item.status !== 'uploading' && !attachUploading"
                link
                type="danger"
                size="small"
                @click="removeAttachUploadItem(idx)"
              >
                移除
              </el-button>
            </div>
          </div>
        </div>

        <div class="upload-options-row">
          <el-checkbox v-model="attachOverwrite">允许覆盖同名文件</el-checkbox>
        </div>
      </div>

      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" :disabled="attachUploading" @click="showUploadDialog = false">关闭</el-button>
          <el-button
            type="primary"
            class="apple-btn primary-btn"
            :loading="attachUploading"
            :disabled="pendingAttachUploadCount === 0"
            @click="executeAttachUpload"
          >
            确认上传 ({{ pendingAttachUploadCount }})
          </el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 删除附件双重确认弹窗 -->
    <ConfirmDialog
      v-model="showDeleteConfirm"
      :title="deleteTarget?.type === 'dir' ? '删除附件目录（双重确认）' : '删除附件文件（双重确认）'"
      :action-type="deleteTarget?.type === 'dir' ? 'delete_dir' : 'delete_file'"
      :target-name="deleteTarget?.name || ''"
      :confirm-keyword="deleteTarget?.name || ''"
      :is-dangerous="true"
      :require-double-confirm="true"
      :loading="deleting"
      :message="deleteTarget ? `完整路径: ${settingsStore.maskPath(deleteTarget.path)}` : ''"
      :extra-warning="'警告：该删除操作会直接从服务器磁盘永久移除目标，无法撤销！'"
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
import DownloadDirControl from './DownloadDirControl.vue'
import FilePreviewDialog from './FilePreviewDialog.vue'
import { useSettingsStore } from '../store/settings'
import { downloadAttachmentDirectory, downloadAttachmentFile } from '../utils/localDownload'
import { isPreviewableExtension, loadPreviewPayload } from '../utils/previewFormatter'
import {
  UploadQueueEntry,
  copyTextToClipboard,
  createFileQueueEntries,
  extractDroppedFiles,
  formatLocalBytes,
  hasFileDragPayload,
  openLocalFilePicker,
  releaseUploadQueueResources,
  splitNativeDroppedItems,
  subscribeNativeFileDrop,
  uploadQueueEntry
} from '../utils/localUpload'
import type { OfficePreviewResult } from '../api'
import {
  AttachmentPath,
  AttachmentDirStat,
  AttachmentFileItem,
  AttachmentOverviewReport,
  AttachmentBrowseResult,
  updateAttachmentPaths,
  getAttachmentsOverview,
  browseAttachments,
  fetchAttachmentBlob,
  deleteServerPath
} from '../api'

const props = defineProps<{
  serverId: string
  attachmentPaths?: AttachmentPath[]
}>()

const emit = defineEmits<{
  (e: 'paths-updated'): void
}>()

const settingsStore = useSettingsStore()

const normalizedPaths = computed<AttachmentPath[]>(() => {
  return (props.attachmentPaths || []).filter(p => p.path && p.path.trim())
})

const workMode = ref<'recent' | 'browse'>('browse')
const overviewLoading = ref(false)
const overviewReport = ref<AttachmentOverviewReport | null>(null)

const selectedRoot = ref('')
const currentSubPath = ref('')
const searchQuery = ref('')
const activeQueryText = ref('')
const browseLoading = ref(false)
const browseResult = ref<AttachmentBrowseResult | null>(null)
const downloadingPath = ref('')

// 目录配置弹窗
const showConfigDialog = ref(false)
const savingPaths = ref(false)
const editingPaths = ref<AttachmentPath[]>([])

// 浏览区上传 & 双重确认删除
const showUploadDialog = ref(false)
const attachFileInputRef = ref<HTMLInputElement | null>(null)
const attachUploadQueue = ref<UploadQueueEntry[]>([])
const attachDragOver = ref(false)
const attachOverwrite = ref(false)
const attachUploading = ref(false)
const attachPickingFiles = ref(false)
const pendingAttachUploadCount = computed(() => attachUploadQueue.value.filter(i => i.status !== 'done').length)
let attachDragDepth = 0
let unsubscribeAttachNativeDrop: (() => void) | null = null

const copiedCurrentDir = ref(false)
let copiedCurrentDirTimer: number | null = null

const showDeleteConfirm = ref(false)
const deleteTarget = ref<AttachmentFileItem | null>(null)
const deleting = ref(false)

const currentBrowseFullDir = computed(() => {
  if (browseResult.value?.currentPath) return browseResult.value.currentPath
  if (!selectedRoot.value) return ''
  return currentSubPath.value ? `${selectedRoot.value}/${currentSubPath.value}` : selectedRoot.value
})

// 预览弹窗
const showPreviewDialog = ref(false)
const previewLoading = ref(false)
const previewError = ref('')
const previewItem = ref<AttachmentFileItem | null>(null)
const previewBlobUrl = ref('')
const previewText = ref('')
const previewEncoding = ref('')
const previewTruncated = ref(false)
const previewOfficeData = ref<OfficePreviewResult | null>(null)

const overviewDirs = computed<AttachmentDirStat[]>(() => {
  if (overviewReport.value?.directories && overviewReport.value.directories.length > 0) {
    return overviewReport.value.directories
  }
  return normalizedPaths.value.map(ap => ({
    name: ap.name || ap.path.split('/').pop() || ap.path,
    path: ap.path,
    exists: true,
    sizeBytes: 0,
    sizeHuman: '-',
    sizeTimedOut: false,
    fileCount: 0,
    recent24hCount: 0,
    diskTotalBytes: 0,
    diskUsedBytes: 0,
    diskAvailBytes: 0,
    diskUsagePercent: 0,
    mountPoint: ''
  }))
})

const subPathSegments = computed(() => {
  if (!currentSubPath.value) return []
  return currentSubPath.value.split('/').filter(Boolean)
})

const isPreviewable = (item: AttachmentFileItem) => {
  if (item.type !== 'file') return false
  return isPreviewableExtension(item.name, item.ext)
}

const fetchOverview = async () => {
  if (!props.serverId || normalizedPaths.value.length === 0) {
    overviewReport.value = null
    return
  }
  overviewLoading.value = true
  try {
    const res: any = await getAttachmentsOverview(props.serverId, 30)
    overviewReport.value = res.data || null
  } catch (err: any) {
    ElMessage.error(`获取附件存储概览失败: ${err.message}`)
  } finally {
    overviewLoading.value = false
  }
}

const fetchBrowse = async () => {
  const root = selectedRoot.value || normalizedPaths.value[0]?.path
  if (!props.serverId || !root) return
  selectedRoot.value = root
  browseLoading.value = true
  try {
    const q = searchQuery.value.trim()
    activeQueryText.value = q
    const res: any = await browseAttachments(props.serverId, {
      root,
      subpath: currentSubPath.value,
      q,
      limit: 200
    })
    browseResult.value = res.data || null
  } catch (err: any) {
    ElMessage.error(`浏览或检索目录失败: ${err.message}`)
  } finally {
    browseLoading.value = false
  }
}

const switchToBrowseMode = () => {
  workMode.value = 'browse'
  if (!selectedRoot.value && normalizedPaths.value.length > 0) {
    selectedRoot.value = normalizedPaths.value[0].path
  }
  if (!browseResult.value) {
    fetchBrowse()
  }
}

const enterBrowseRoot = (rootPath: string) => {
  workMode.value = 'browse'
  selectedRoot.value = rootPath
  currentSubPath.value = ''
  searchQuery.value = ''
  fetchBrowse()
}

const handleRootChanged = () => {
  currentSubPath.value = ''
  fetchBrowse()
}

const navigateSubPath = (sub: string) => {
  currentSubPath.value = sub
  searchQuery.value = ''
  fetchBrowse()
}

const triggerBrowseSearch = () => {
  fetchBrowse()
}

const resetToRootBrowse = () => {
  searchQuery.value = ''
  currentSubPath.value = ''
  fetchBrowse()
}

const jumpToContainingDir = (item: AttachmentFileItem) => {
  workMode.value = 'browse'
  selectedRoot.value = item.rootPath
  const segs = (item.relPath || '').split('/').filter(Boolean)
  segs.pop()
  currentSubPath.value = segs.join('/')
  searchQuery.value = ''
  fetchBrowse()
}

const handleEntryClick = (row: AttachmentFileItem) => {
  if (row.type === 'dir') {
    navigateSubPath(row.relPath)
    return
  }
  if (isPreviewable(row)) {
    handlePreviewFile(row)
  }
}

const handleDownloadFile = async (item: AttachmentFileItem) => {
  if (!props.serverId) return
  downloadingPath.value = item.path
  try {
    await downloadAttachmentFile(props.serverId, item.rootPath, item.path, item.name)
  } catch (err: any) {
    ElMessage.error(`下载失败: ${err.message}`)
  } finally {
    downloadingPath.value = ''
  }
}

const handleDownloadDir = async (item: AttachmentFileItem) => {
  if (!props.serverId) return
  downloadingPath.value = item.path
  try {
    await downloadAttachmentDirectory(props.serverId, item.rootPath, item.path, item.name)
  } catch (err: any) {
    ElMessage.error(`打包下载目录失败: ${err.message}`)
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
  previewEncoding.value = ''
  previewTruncated.value = false
  previewOfficeData.value = null
  previewError.value = ''
}

const handlePreviewFile = async (item: AttachmentFileItem) => {
  if (item.sizeBytes > 15 * 1024 * 1024) {
    ElMessage.warning('文件超过 15MB，建议直接下载到本地查看')
    return
  }
  cleanupPreview()
  previewItem.value = item
  showPreviewDialog.value = true
  previewLoading.value = true

  try {
    const { blob } = await fetchAttachmentBlob(props.serverId, item.rootPath, item.path, true)
    const loaded = await loadPreviewPayload(item.name, item.ext, blob)
    previewBlobUrl.value = loaded.blobUrl
    previewText.value = loaded.rawText
    previewEncoding.value = loaded.encoding
    previewTruncated.value = loaded.textTruncated
    previewOfficeData.value = loaded.officeData
  } catch (err: any) {
    previewError.value = err.message || '预览加载失败'
  } finally {
    previewLoading.value = false
  }
}

const copyRelPath = async (item: AttachmentFileItem) => {
  const val = settingsStore.hideSensitive ? item.name : (item.relPath || item.path)
  try {
    await copyTextToClipboard(val)
    ElMessage.success('已复制路径信息')
  } catch {
    ElMessage.warning('复制失败，请手动复制')
  }
}

const copyCurrentDirPath = async () => {
  const dir = currentBrowseFullDir.value
  if (!dir) return
  if (settingsStore.hideSensitive) {
    ElMessage.warning('请先关闭「隐藏敏感信息」后再复制完整目录路径')
    return
  }
  try {
    await copyTextToClipboard(dir)
    copiedCurrentDir.value = true
    if (copiedCurrentDirTimer !== null) {
      window.clearTimeout(copiedCurrentDirTimer)
    }
    copiedCurrentDirTimer = window.setTimeout(() => {
      copiedCurrentDir.value = false
      copiedCurrentDirTimer = null
    }, 1800)
    ElMessage.success(`已复制当前目录：${dir}`)
  } catch {
    ElMessage.warning('复制失败，请手动复制')
  }
}

// 配置弹窗操作
const openPathConfigDialog = () => {
  editingPaths.value = normalizedPaths.value.length > 0
    ? normalizedPaths.value.map(p => ({ ...p }))
    : [{ name: '默认附件目录', path: '/data/attachments' }]
  showConfigDialog.value = true
}

const quickAddDefaultPath = () => {
  const target = '/data/attachments'
  if (!editingPaths.value.some(item => item.path.replace(/\/+$/, '') === target)) {
    editingPaths.value.push({ name: '默认附件目录', path: target })
  }
}

const saveEditedPaths = async () => {
  const cleaned: AttachmentPath[] = []
  const seen = new Set<string>()
  for (const row of editingPaths.value) {
    const raw = (row.path || '').trim()
    if (!raw) continue
    const clean = raw === '/' ? '/' : raw.replace(/\/+$/, '')
    if (!clean.startsWith('/')) {
      ElMessage.warning(`目录 [${raw}] 必须是以 / 开头的绝对路径`)
      return
    }
    if (seen.has(clean)) continue
    seen.add(clean)
    cleaned.push({ name: (row.name || '').trim(), path: clean })
  }

  savingPaths.value = true
  try {
    await updateAttachmentPaths(props.serverId, cleaned)
    ElMessage.success('附件存储目录配置已更新')
    showConfigDialog.value = false
    emit('paths-updated')
  } catch (err: any) {
    ElMessage.error(`保存目录失败: ${err.message}`)
  } finally {
    savingPaths.value = false
  }
}

const isDeletablePath = (p: string) => {
  return (p || '').replace(/^\/+/, '').split('/').filter(Boolean).length >= 2
}

const warnAttachSkippedDirs = (skippedDirs: string[]) => {
  if (skippedDirs.length === 0) return
  const preview = skippedDirs.slice(0, 3).join('、')
  const suffix = skippedDirs.length > 3 ? ` 等 ${skippedDirs.length} 项` : ''
  ElMessage.warning(`暂不支持直接拖拽文件夹，已跳过：${preview}${suffix}（请拖拽文件或打包后上传）`)
}

const cleanupAttachDropState = () => {
  attachDragDepth = 0
  attachDragOver.value = false
  if (unsubscribeAttachNativeDrop) {
    unsubscribeAttachNativeDrop()
    unsubscribeAttachNativeDrop = null
  }
}

const resetAttachUploadQueue = () => {
  if (attachUploadQueue.value.length > 0) {
    releaseUploadQueueResources(attachUploadQueue.value)
    attachUploadQueue.value = []
  }
}

const openUploadModal = () => {
  resetAttachUploadQueue()
  attachOverwrite.value = false
  attachDragDepth = 0
  attachDragOver.value = false
  showUploadDialog.value = true
}

const removeAttachUploadItem = (idx: number) => {
  const [removed] = attachUploadQueue.value.splice(idx, 1)
  if (removed) {
    releaseUploadQueueResources([removed])
  }
}

const triggerAttachFilePicker = async () => {
  if (attachUploading.value || attachPickingFiles.value) return
  attachPickingFiles.value = true
  try {
    const res = await openLocalFilePicker(attachFileInputRef.value, {
      multiple: true,
      prompt: '选择要上传到当前附件目录的本地文件'
    })
    if (res.usedNativePicker && !res.cancelled && res.entries.length > 0) {
      attachUploadQueue.value.push(...res.entries)
    }
  } finally {
    attachPickingFiles.value = false
  }
}

const handleAttachFilesChosen = (e: Event) => {
  const input = e.target as HTMLInputElement
  if (input.files && input.files.length > 0) {
    attachUploadQueue.value.push(...createFileQueueEntries(Array.from(input.files)))
  }
  input.value = ''
}

const handleAttachDragEnter = (e: DragEvent) => {
  if (!hasFileDragPayload(e.dataTransfer)) return
  attachDragDepth++
  attachDragOver.value = true
}

const handleAttachDragOver = (e: DragEvent) => {
  if (!hasFileDragPayload(e.dataTransfer)) return
  if (e.dataTransfer) {
    e.dataTransfer.dropEffect = 'copy'
  }
  attachDragOver.value = true
}

const handleAttachDragLeave = () => {
  attachDragDepth = Math.max(0, attachDragDepth - 1)
  if (attachDragDepth === 0) {
    attachDragOver.value = false
  }
}

const handleAttachDrop = (e: DragEvent) => {
  attachDragDepth = 0
  attachDragOver.value = false
  if (attachUploading.value) return
  const { files, skippedDirs } = extractDroppedFiles(e.dataTransfer)
  warnAttachSkippedDirs(skippedDirs)
  if (files.length > 0) {
    attachUploadQueue.value.push(...createFileQueueEntries(files))
  }
}

watch(showUploadDialog, (visible) => {
  if (visible) {
    cleanupAttachDropState()
    unsubscribeAttachNativeDrop = subscribeNativeFileDrop({
      onDragState: (state) => {
        if (state === 'enter') {
          attachDragOver.value = true
        } else {
          attachDragDepth = 0
          attachDragOver.value = false
        }
      },
      onDrop: (items) => {
        attachDragDepth = 0
        attachDragOver.value = false
        if (attachUploading.value) return
        const { entries, skippedDirs } = splitNativeDroppedItems(items)
        warnAttachSkippedDirs(skippedDirs)
        if (entries.length > 0) {
          attachUploadQueue.value.push(...entries)
        }
      }
    })
  } else {
    cleanupAttachDropState()
    resetAttachUploadQueue()
  }
})

const executeAttachUpload = async () => {
  const destDir = currentBrowseFullDir.value
  if (!destDir || attachUploading.value || pendingAttachUploadCount.value === 0) return
  attachUploading.value = true
  let okCount = 0
  for (const item of attachUploadQueue.value) {
    if (item.status === 'done') continue
    item.status = 'uploading'
    item.error = ''
    try {
      await uploadQueueEntry(props.serverId, destDir, item, attachOverwrite.value)
      item.status = 'done'
      okCount++
    } catch (err: any) {
      item.status = 'error'
      item.error = err.message
    }
  }
  attachUploading.value = false
  if (okCount > 0) {
    ElMessage.success(`成功上传 ${okCount} 个文件`)
    await fetchBrowse()
  }
}

const triggerDeleteConfirm = (item: AttachmentFileItem) => {
  if (!isDeletablePath(item.path)) {
    ElMessage.warning('安全保护：禁止直接删除一级目录或根目录')
    return
  }
  deleteTarget.value = item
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
    await fetchBrowse()
  } catch (err: any) {
    ElMessage.error(`删除失败: ${err.message}`)
  } finally {
    deleting.value = false
  }
}

// 搜索框清空时自动恢复当前目录列表
watch(searchQuery, (val, oldVal) => {
  if (workMode.value === 'browse' && oldVal && !val.trim()) {
    fetchBrowse()
  }
})

watch(
  () => [props.serverId, JSON.stringify(normalizedPaths.value)],
  () => {
    selectedRoot.value = normalizedPaths.value[0]?.path || ''
    currentSubPath.value = ''
    browseResult.value = null
    overviewReport.value = null
    if (normalizedPaths.value.length > 0) {
      workMode.value = 'browse'
      fetchBrowse()
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  if (copiedCurrentDirTimer !== null) {
    window.clearTimeout(copiedCurrentDirTimer)
    copiedCurrentDirTimer = null
  }
  cleanupAttachDropState()
  resetAttachUploadQueue()
  cleanupPreview()
})

defineExpose({ refresh: fetchBrowse, refreshStats: fetchOverview })
</script>

<style scoped>
.panel-section {
  display: flex;
  flex-direction: column;
  flex: 1;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}

.attachment-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  flex-wrap: wrap;
  flex-shrink: 0;
}

.browse-panel {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.att-table-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.att-table-wrap :deep(.el-table) {
  flex: 1;
  min-height: 0;
}

.view-controls {
  display: flex;
  align-items: center;
  gap: 8px;
}

.empty-guide-card {
  background: var(--bg-surface);
  border: 1px dashed var(--border-strong);
  border-radius: var(--radius-lg);
  padding: 52px 24px;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 12px;
}

.empty-guide-icon {
  color: var(--ink-muted);
}

.empty-guide-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--ink-primary);
}

.empty-guide-desc {
  font-size: 13px;
  color: var(--ink-secondary);
  max-width: 540px;
  line-height: 1.6;
}

.empty-guide-desc code {
  background: var(--bg-subtle);
  padding: 2px 6px;
  border-radius: 4px;
  font-family: var(--font-mono);
}

.dir-cards-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(290px, 1fr));
  gap: 12px;
  margin-bottom: 12px;
  flex-shrink: 0;
  max-height: 158px;
  overflow-y: auto;
}

.dir-stat-card {
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-lg);
  padding: 14px 16px;
  cursor: pointer;
  transition: all 0.16s ease;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.dir-stat-card:hover {
  border-color: var(--border-strong);
  box-shadow: var(--shadow-sm);
}

.dir-stat-card.active {
  border-color: var(--accent-primary);
  box-shadow: 0 0 0 1px var(--accent-primary);
}

.dir-stat-card.missing {
  border-color: var(--status-warn-border);
}

.dir-card-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.dir-name-box {
  display: flex;
  align-items: center;
  gap: 6px;
}

.dir-icon {
  color: var(--accent-primary);
  flex-shrink: 0;
}

.dir-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--ink-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.dir-path {
  font-size: 12px;
  color: var(--ink-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.dir-metrics-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 8px 10px;
}

.dir-metric {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.dir-metric .k {
  font-size: 11px;
  color: var(--ink-muted);
}

.dir-metric .v {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
}

.dir-disk-bar {
  display: flex;
  align-items: center;
  gap: 8px;
}

.disk-bar-track {
  flex: 1;
  height: 5px;
  background: var(--bg-subtle);
  border-radius: 999px;
  overflow: hidden;
}

.disk-bar-fill {
  height: 100%;
  background: var(--accent-primary);
  border-radius: 999px;
}

.disk-bar-fill.warn {
  background: var(--status-warn);
}

.disk-bar-fill.danger {
  background: var(--status-danger);
}

.disk-mount {
  font-size: 11px;
  color: var(--ink-muted);
}

.attachment-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 10px;
  flex-shrink: 0;
}

.segmented-control {
  display: inline-flex;
  align-items: center;
  background: var(--seg-track-bg);
  border: 1px solid var(--seg-track-border);
  border-radius: var(--radius-md);
  padding: 3px;
  gap: 3px;
}

.seg-btn {
  border: 1px solid transparent;
  background: transparent;
  padding: 5px 12px;
  border-radius: 7px;
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1.25;
  color: var(--ink-secondary);
  cursor: pointer;
  transition: all 0.15s ease;
}

.seg-btn:hover {
  color: var(--ink-primary);
}

.seg-btn.active {
  background: var(--seg-active-bg);
  border-color: var(--seg-active-border);
  color: var(--seg-active-text);
  font-weight: 600;
  box-shadow: var(--seg-active-shadow);
}

.browse-search-box {
  flex: 1;
  min-width: 240px;
  max-width: 440px;
}

.summary-pill {
  font-size: 12px;
  color: var(--ink-secondary);
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  padding: 4px 10px;
  border-radius: var(--radius-pill);
}

.breadcrumb-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  background: var(--bg-surface);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 7px 12px;
  margin-bottom: 8px;
  flex-shrink: 0;
}

.crumb-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: none;
  background: transparent;
  color: var(--accent-primary);
  font-size: 12.5px;
  font-family: var(--font-mono);
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 4px;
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

.crumb-copy-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: 4px;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-strong);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1.4;
  cursor: pointer;
  transition: all 0.15s ease;
  flex-shrink: 0;
}

.crumb-copy-btn:hover {
  border-color: var(--accent-primary);
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
}

.crumb-copy-btn.copied {
  border-color: var(--status-ok);
  color: var(--status-ok);
  background: var(--status-ok-bg);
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
  flex-shrink: 0;
}

.upload-target-row .val {
  color: var(--ink-primary);
  font-weight: 600;
  word-break: break-all;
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
  background: var(--accent-primary-soft, rgba(0, 113, 227, 0.08));
}

.hidden-file-input {
  display: none;
}

.upload-dropzone .drop-icon,
.upload-dropzone .drop-title,
.upload-dropzone .drop-sub {
  pointer-events: none;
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

.upload-options-row {
  margin-top: 12px;
}

.pill-ok,
.pill-warn,
.pill-gray,
.pill-danger {
  display: inline-flex;
  align-items: center;
  padding: 2px 7px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 500;
}

.pill-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.pill-warn {
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.pill-gray {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.pill-danger {
  background: var(--status-danger-bg, rgba(217, 56, 41, 0.1));
  color: var(--status-danger, #d93829);
}

.query-badge {
  margin-left: auto;
  font-size: 11.5px;
  background: var(--status-info-bg, rgba(0, 113, 227, 0.1));
  color: var(--accent-primary);
  padding: 2px 8px;
  border-radius: var(--radius-pill);
}

.truncated-hint {
  font-size: 11.5px;
  color: var(--status-warn);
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

.action-buttons {
  display: flex;
  align-items: center;
  gap: 6px;
}

.config-dialog-tip {
  font-size: 12.5px;
  color: var(--ink-secondary);
  margin-bottom: 12px;
  line-height: 1.5;
}

.config-dialog-tip code {
  background: var(--bg-subtle);
  padding: 2px 6px;
  border-radius: 4px;
  font-family: var(--font-mono);
}

.editing-paths-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 12px;
}

.editing-path-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.empty-editing-hint {
  font-size: 12.5px;
  color: var(--ink-muted);
  text-align: center;
  padding: 16px;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
}

.quick-add-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.card-stat-trigger {
  border: 1px solid var(--border-strong);
  background: var(--bg-subtle);
  color: var(--accent-primary);
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: var(--radius-pill);
  cursor: pointer;
  flex-shrink: 0;
  transition: all 0.14s ease;
}

.card-stat-trigger:hover:not(:disabled) {
  background: var(--accent-primary-soft);
  border-color: var(--accent-primary);
}

.card-stat-trigger:disabled {
  opacity: 0.6;
  cursor: wait;
}

.manual-scan-guide {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  gap: 10px;
  padding: 44px 20px;
}

.manual-scan-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--ink-primary);
}

.manual-scan-desc {
  font-size: 12.5px;
  color: var(--ink-secondary);
  max-width: 520px;
  line-height: 1.6;
}

.metric-nowrap {
  display: inline-block;
  white-space: nowrap;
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
