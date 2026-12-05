<template>
  <div v-if="transferState.supported && transferState.tasks.length > 0" class="transfer-dock">
    <!-- 折叠态胶囊 -->
    <button
      v-if="!transferState.panelExpanded"
      type="button"
      class="transfer-pill"
      @click="transferState.panelExpanded = true"
    >
      <span class="pill-dot" :class="{ active: activeCount > 0, paused: activeCount === 0 && resumableCount > 0 }"></span>
      <span class="pill-title">
        <template v-if="activeCount > 0">
          下载中 ({{ activeCount }}) · {{ overallPercentText }}
        </template>
        <template v-else-if="resumableCount > 0">
          下载断点 ({{ resumableCount }} 个待续传)
        </template>
        <template v-else>
          传输完成 ({{ transferState.tasks.length }})
        </template>
      </span>
      <span class="pill-expand">展开</span>
    </button>

    <!-- 展开态任务队列面板 -->
    <div v-else class="transfer-card">
      <div class="card-header">
        <div class="header-left">
          <AppIcon name="download" :size="15" class="header-icon" />
          <span class="header-title">分段下载任务</span>
          <span v-if="activeCount > 0" class="header-badge active">{{ activeCount }} 进行中</span>
          <span v-else-if="resumableCount > 0" class="header-badge paused">{{ resumableCount }} 可续传</span>
        </div>
        <div class="header-actions">
          <el-button
            v-if="completedCount > 0"
            link
            size="small"
            @click="handleClearCompleted"
          >
            清理已完成
          </el-button>
          <el-button link size="small" @click="transferState.panelExpanded = false">
            收起
          </el-button>
        </div>
      </div>

      <div class="task-list">
        <div v-for="task in transferState.tasks" :key="task.id" class="task-item">
          <div class="task-top">
            <div class="task-name-wrap">
              <span class="task-name mono-val" :title="task.fileName">{{ task.fileName }}</span>
              <span class="task-server">{{ task.serverName || '主机' }}</span>
            </div>
            <span class="status-tag" :class="task.status">
              {{ statusLabel(task) }}
            </span>
          </div>

          <el-progress
            :percentage="displayPercent(task)"
            :stroke-width="6"
            :show-text="false"
            :status="progressStatus(task)"
          />

          <div class="task-metrics tabular-nums">
            <span>
              <template v-if="task.stage === 'packing'">
                本地封装 ZIP {{ Math.round(task.packingPercent || 0) }}% ({{ task.totalFiles }} 个文件)
              </template>
              <template v-else>
                {{ formatBytesHuman(task.completedBytes) }} / {{ formatBytesHuman(task.totalBytes) }}
                <template v-if="task.totalChunks > 1"> · {{ task.completedChunks }}/{{ task.totalChunks }} 段</template>
              </template>
            </span>

            <span v-if="task.status === 'running' && task.stage === 'downloading'" class="speed-eta">
              <template v-if="task.speedBytesPerSec > 0">{{ formatSpeedHuman(task.speedBytesPerSec) }}</template>
              <template v-if="task.etaSeconds > 0"> · {{ formatEtaHuman(task.etaSeconds) }}</template>
            </span>
          </div>

          <div class="task-path mono-val" :title="displayTargetPath(task.targetPath)">
            {{ displayTargetPath(task.targetPath) }}
          </div>

          <div v-if="task.error && task.status === 'failed'" class="task-error">
            {{ task.error }}
          </div>

          <div class="task-ops">
            <template v-if="task.status === 'running'">
              <el-button
                size="small"
                class="apple-btn"
                :loading="busyIds[task.id]"
                @click="handlePause(task.id)"
              >
                暂停
              </el-button>
              <el-button
                size="small"
                type="danger"
                plain
                :loading="busyIds[task.id]"
                @click="handleDelete(task)"
              >
                取消
              </el-button>
            </template>

            <template v-else-if="task.status === 'paused' || task.status === 'failed'">
              <el-button
                v-if="task.resumable"
                size="small"
                type="primary"
                class="apple-btn primary-btn"
                :loading="busyIds[task.id]"
                @click="handleResume(task.id)"
              >
                继续下载
              </el-button>
              <el-button
                size="small"
                class="apple-btn"
                :loading="busyIds[task.id]"
                @click="handleDelete(task)"
              >
                删除断点
              </el-button>
            </template>

            <template v-else>
              <el-button size="small" type="primary" plain @click="handleReveal(task.targetPath)">
                {{ revealLabel }}
              </el-button>
              <el-button size="small" class="apple-btn" @click="handleDelete(task)">
                移除
              </el-button>
            </template>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive } from 'vue'
import { ElMessage } from 'element-plus'
import AppIcon from './AppIcon.vue'
import { TransferTask } from '../api'
import { useSettingsStore } from '../store/settings'
import { localDownloadState, revealSavedPath } from '../utils/localDownload'
import {
  clearCompletedTransferTasks,
  deleteTransferTask,
  formatBytesHuman,
  formatEtaHuman,
  formatSpeedHuman,
  pauseTransferTask,
  resumeTransferTask,
  syncTransfersOnce,
  transferState
} from '../utils/transferStore'

const settingsStore = useSettingsStore()
const busyIds = reactive<Record<string, boolean>>({})

onMounted(() => {
  void syncTransfersOnce().then(tasks => {
    if (tasks.some(t => t.status === 'running' || (t.resumable && t.status === 'paused'))) {
      transferState.panelExpanded = true
    }
  })
})

const activeCount = computed(() => transferState.tasks.filter(t => t.status === 'running').length)
const resumableCount = computed(
  () => transferState.tasks.filter(t => (t.status === 'paused' || t.status === 'failed') && t.resumable).length
)
const completedCount = computed(() => transferState.tasks.filter(t => t.status === 'completed').length)

const overallPercentText = computed(() => {
  const running = transferState.tasks.filter(t => t.status === 'running')
  if (running.length === 0) return '0%'
  const total = running.reduce((acc, t) => acc + (t.totalBytes || 0), 0)
  const done = running.reduce((acc, t) => acc + (t.completedBytes || 0), 0)
  if (total <= 0) return `${Math.round(running[0].progressPercent || 0)}%`
  return `${Math.min(100, Math.round((done * 100) / total))}%`
})

const revealLabel = computed(() => {
  const w = window as unknown as { __MONITOR_DESKTOP__?: { platform?: string } }
  if (w.__MONITOR_DESKTOP__?.platform === 'macos' || localDownloadState.os === 'darwin') {
    return '在访达中显示'
  }
  return '打开所在目录'
})

function displayPercent(task: TransferTask): number {
  if (task.status === 'completed') return 100
  if (task.stage === 'packing') return Math.min(100, Math.max(0, Number((task.packingPercent || 0).toFixed(1))))
  return Math.min(100, Math.max(0, Number((task.progressPercent || 0).toFixed(1))))
}

function progressStatus(task: TransferTask): '' | 'success' | 'exception' | 'warning' {
  if (task.status === 'completed') return 'success'
  if (task.status === 'failed') return 'exception'
  if (task.status === 'paused') return 'warning'
  return ''
}

function statusLabel(task: TransferTask): string {
  if (task.status === 'completed') return '已完成'
  if (task.status === 'paused') return '已暂停 · 可续传'
  if (task.status === 'failed') return task.resumable ? '中断 · 可续传' : '失败'
  if (task.stage === 'packing') return '封装 ZIP 中'
  if (task.stage === 'scanning') return '扫描清单'
  return '分段下载中'
}

function displayTargetPath(p: string): string {
  if (!p) return ''
  return settingsStore.hideSensitive ? settingsStore.maskPath(p) : p
}

async function handlePause(taskId: string) {
  busyIds[taskId] = true
  try {
    await pauseTransferTask(taskId)
  } catch (err: any) {
    ElMessage.error(`暂停失败: ${err?.message || err}`)
  } finally {
    busyIds[taskId] = false
  }
}

async function handleResume(taskId: string) {
  busyIds[taskId] = true
  try {
    await resumeTransferTask(taskId)
  } catch (err: any) {
    ElMessage.error(`继续下载失败: ${err?.message || err}`)
  } finally {
    busyIds[taskId] = false
  }
}

async function handleDelete(task: TransferTask) {
  busyIds[task.id] = true
  try {
    await deleteTransferTask(task.id)
  } catch (err: any) {
    ElMessage.error(`移除任务失败: ${err?.message || err}`)
  } finally {
    busyIds[task.id] = false
  }
}

async function handleClearCompleted() {
  try {
    await clearCompletedTransferTasks()
  } catch (err: any) {
    ElMessage.error(`清理失败: ${err?.message || err}`)
  }
}

async function handleReveal(targetPath: string) {
  try {
    await revealSavedPath(targetPath)
  } catch (err: any) {
    ElMessage.error(`打开目录失败: ${err?.message || err}`)
  }
}
</script>

<style scoped>
.transfer-dock {
  position: fixed;
  right: 20px;
  bottom: 20px;
  z-index: 2100;
}

.transfer-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 9px 14px;
  border-radius: var(--radius-pill);
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
  box-shadow: var(--shadow-hover);
  color: var(--ink-primary);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

.pill-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--status-ok);
}

.pill-dot.active {
  background: var(--accent-primary);
  box-shadow: 0 0 0 3px var(--accent-primary-soft);
}

.pill-dot.paused {
  background: var(--status-warn);
}

.pill-expand {
  font-size: 12px;
  color: var(--accent-primary);
  margin-left: 2px;
}

.transfer-card {
  width: 400px;
  max-width: calc(100vw - 32px);
  max-height: 440px;
  display: flex;
  flex-direction: column;
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-hover);
  overflow: hidden;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 14px;
  border-bottom: 1px solid var(--border-hairline);
  background: var(--bg-toolbar);
}

.header-left {
  display: flex;
  align-items: center;
  gap: 7px;
}

.header-icon {
  color: var(--accent-primary);
}

.header-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-primary);
}

.header-badge {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  font-weight: 500;
}

.header-badge.active {
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
}

.header-badge.paused {
  color: var(--status-warn);
  background: var(--status-warn-bg);
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.task-list {
  overflow-y: auto;
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.task-item {
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 10px 11px;
  background: var(--bg-canvas);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.task-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.task-name-wrap {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 1;
}

.task-name {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.task-server {
  font-size: 11px;
  color: var(--ink-muted);
  flex-shrink: 0;
}

.status-tag {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  flex-shrink: 0;
  font-weight: 500;
}

.status-tag.running {
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
}

.status-tag.paused {
  color: var(--status-warn);
  background: var(--status-warn-bg);
}

.status-tag.failed {
  color: var(--status-danger);
  background: var(--status-danger-bg);
}

.status-tag.completed {
  color: var(--status-ok);
  background: var(--status-ok-bg);
}

.task-metrics {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11.5px;
  color: var(--ink-secondary);
}

.speed-eta {
  color: var(--accent-primary);
  font-weight: 500;
}

.task-path {
  font-size: 11px;
  color: var(--ink-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.task-error {
  font-size: 11.5px;
  color: var(--status-danger);
  background: var(--status-danger-bg);
  border-radius: var(--radius-sm);
  padding: 4px 7px;
  word-break: break-word;
}

.task-ops {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 2px;
}
</style>
