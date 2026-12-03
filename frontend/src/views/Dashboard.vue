<template>
  <div class="apple-shell">
    <!-- 顶部 macOS 原生通栏工具栏（左侧预留交通灯安全区） -->
    <header class="apple-topbar" @mousedown="handleHeaderMouseDown" @dblclick="handleHeaderDblClick">
      <div class="toolbar-left">
        <div class="brand">
          <span class="brand-mark">
            <AppIcon name="server" :size="16" />
          </span>
          <span class="brand-text">Multi-Server Monitor</span>
        </div>

        <div class="network-pill">
          <span class="status-indicator ok"></span>
          <span>本机网络直通 (VPN / 内网直连)</span>
        </div>

        <div class="count-pill tabular-nums">
          {{ serverStore.servers.length }} 台受控主机
        </div>
      </div>

      <div class="toolbar-right">
        <button
          type="button"
          class="version-pill tabular-nums"
          title="检查版本更新与热更新中心"
          @click="showUpdateModal = true"
        >
          <AppIcon name="update" :size="13" />
          <span>v{{ appVersion }}</span>
          <span v-if="hasAvailableUpdate" class="update-dot" title="发现新版本"></span>
        </button>

        <el-button type="primary" class="apple-btn primary-btn" :icon="Plus" @click="handleAddServer">
          添加服务器
        </el-button>
        <el-button class="apple-btn" :icon="Upload" @click="handleImportExport">
          导入 / 导出
        </el-button>
        <el-button class="apple-btn" :icon="Document" @click="showAuditDrawer = true">
          审计日志
        </el-button>
        <el-button class="apple-btn" :icon="Refresh" :loading="refreshing" @click="refreshAll">
          刷新
        </el-button>
      </div>
    </header>

    <!-- 主工作区 -->
    <main class="apple-content">
      <!-- 空状态 -->
      <div v-if="!loading && serverStore.servers.length === 0" class="empty-stage">
        <div class="empty-card">
          <div class="empty-icon-wrap">
            <AppIcon name="server" :size="32" />
          </div>
          <h1 class="empty-title">尚未接入受控服务器</h1>
          <p class="empty-desc">
            免装任何 Agent 探针，直接通过标准 SSH 协议实时采集 CPU、内存、存储、Docker 容器与镜像，以及备份目录状态。
          </p>
          <div class="empty-actions">
            <el-button type="primary" size="large" class="apple-btn primary-btn" :icon="Plus" @click="handleAddServer">
              添加第一台服务器
            </el-button>
            <el-button size="large" class="apple-btn" :icon="Upload" @click="handleImportExport">
              导入已有配置
            </el-button>
          </div>
          <div class="empty-note">
            <AppIcon name="info" :size="16" class="note-icon" />
            <div>
              <div class="note-title">内网 VPN 直连说明</div>
              <div class="note-desc">
                本系统完全运行在您本机网络栈上。只要已连接目标内网 VPN，输入内网 IP（例如 <code>192.168.1.100</code>）与 SSH 凭据即可直连。
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 主机网格 -->
      <div v-else v-loading="loading" class="server-grid">
        <article
          v-for="s in serverStore.servers"
          :key="s.id"
          class="server-card"
          @click="goToDetail(s.id)"
        >
          <!-- 头部：状态点 + 名称 + 地址 -->
          <div class="card-header">
            <div class="header-left min-w-0-safe">
              <span
                class="status-dot"
                :class="{
                  online: serverStatus[s.id]?.online,
                  offline: serverStatus[s.id] && !serverStatus[s.id]?.online,
                  checking: !serverStatus[s.id]
                }"
              />
              <h2 class="server-name" :title="s.name">{{ s.name }}</h2>
            </div>
            <span class="host-pill tabular-nums">{{ s.host }}:{{ s.port }}</span>
          </div>

          <!-- 副信息 -->
          <div class="server-meta-row">
            <span class="meta-tag">
              <AppIcon name="user" :size="13" />
              {{ s.user }}
            </span>
            <span v-if="serverStatus[s.id]?.metrics?.os" class="meta-tag os-tag">
              {{ serverStatus[s.id]?.metrics?.os }}
            </span>
            <span v-if="serverStatus[s.id]?.latency" class="meta-tag latency-tag tabular-nums">
              <AppIcon name="activity" :size="12" />
              {{ serverStatus[s.id]?.latency }}
            </span>
            <span v-else-if="serverStatus[s.id]?.online === false" class="meta-tag offline-tag">
              连接离线
            </span>
          </div>

          <!-- 去嵌套的轻量指标区块 -->
          <div class="metrics-section">
            <div class="metric-item">
              <div class="metric-header">
                <span class="metric-name">CPU 占用</span>
                <span
                  class="metric-val tabular-nums"
                  :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0) }"
                >
                  {{ (serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0).toFixed(1) }}%
                </span>
              </div>
              <div class="progress-track">
                <div
                  class="progress-bar"
                  :style="{
                    width: `${Math.min(100, Math.round(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0))}%`,
                    backgroundColor: getProgressColor(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0)
                  }"
                />
              </div>
            </div>

            <div class="metric-item">
              <div class="metric-header">
                <span class="metric-name">内存使用</span>
                <span
                  class="metric-val tabular-nums"
                  :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0) }"
                >
                  {{ (serverStatus[s.id]?.metrics?.memory?.usagePercent || 0).toFixed(1) }}%
                  <span v-if="serverStatus[s.id]?.metrics?.memory" class="sub-size">
                    ({{ formatBytes(serverStatus[s.id]?.metrics?.memory?.usedBytes || 0) }} / {{ formatBytes(serverStatus[s.id]?.metrics?.memory?.totalBytes || 0) }})
                  </span>
                </span>
              </div>
              <div class="progress-track">
                <div
                  class="progress-bar"
                  :style="{
                    width: `${Math.min(100, Math.round(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0))}%`,
                    backgroundColor: getProgressColor(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0)
                  }"
                />
              </div>
            </div>

            <div v-if="serverStatus[s.id]?.metrics?.disks?.length" class="metric-item">
              <div class="metric-header">
                <span class="metric-name">根磁盘 /</span>
                <span
                  class="metric-val tabular-nums"
                  :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.disks[0]?.usagePercent || 0) }"
                >
                  {{ (serverStatus[s.id]?.metrics?.disks[0]?.usagePercent || 0).toFixed(1) }}%
                  <span class="sub-size">
                    ({{ formatBytes(serverStatus[s.id]?.metrics?.disks[0]?.usedBytes || 0) }} / {{ formatBytes(serverStatus[s.id]?.metrics?.disks[0]?.totalBytes || 0) }})
                  </span>
                </span>
              </div>
              <div class="progress-track">
                <div
                  class="progress-bar"
                  :style="{
                    width: `${Math.min(100, Math.round(serverStatus[s.id]?.metrics?.disks[0]?.usagePercent || 0))}%`,
                    backgroundColor: getProgressColor(serverStatus[s.id]?.metrics?.disks[0]?.usagePercent || 0)
                  }"
                />
              </div>
            </div>
          </div>

          <!-- 底部操作 -->
          <div class="card-footer" @click.stop>
            <div class="footer-badges">
              <span
                v-if="serverStatus[s.id]?.metrics?.dockerTotal !== undefined"
                class="docker-capsule tabular-nums"
                :class="serverStatus[s.id]?.metrics?.dockerRun > 0 ? 'docker-active' : 'docker-idle'"
              >
                <AppIcon name="container" :size="13" />
                <template v-if="(serverStatus[s.id]?.metrics?.dockerImages ?? 0) > 0">
                  容器 {{ serverStatus[s.id]?.metrics?.dockerRun }}/{{ serverStatus[s.id]?.metrics?.dockerTotal }} · 镜像 {{ serverStatus[s.id]?.metrics?.dockerImages }}
                </template>
                <template v-else>
                  Docker {{ serverStatus[s.id]?.metrics?.dockerRun }} / {{ serverStatus[s.id]?.metrics?.dockerTotal }}
                </template>
              </span>
              <span v-else class="docker-capsule docker-none">
                Docker 未运行
              </span>
            </div>

            <div class="footer-actions">
              <el-button
                type="primary"
                plain
                size="small"
                class="apple-btn"
                @click.stop="goToDetail(s.id)"
              >
                进入控制台
              </el-button>
              <el-button
                size="small"
                class="icon-btn"
                :icon="Edit"
                circle
                aria-label="编辑服务器配置"
                title="编辑配置"
                @click.stop="handleEditServer(s)"
              />
              <el-button
                size="small"
                type="danger"
                plain
                class="icon-btn"
                :icon="Delete"
                circle
                aria-label="删除服务器"
                title="删除服务器"
                @click.stop="handleDeleteServer(s)"
              />
            </div>
          </div>
        </article>
      </div>
    </main>

    <!-- 服务器配置弹窗 -->
    <ServerConfig
      v-model="showConfigModal"
      :edit-data="editingServer"
      @success="handleConfigSuccess"
    />

    <!-- 导入导出弹窗 -->
    <el-dialog v-model="showImportExportModal" title="服务器配置导入与导出 (JSON)" width="600px">
      <el-alert
        title="本地配置安全隔离"
        type="info"
        description="您可以将配置导出为标准的 JSON 文件保存在本地。敏感配置仅保存在您的本机，绝不上云。"
        :closable="false"
        style="margin-bottom: 14px;"
      />
      <el-input
        v-model="importExportText"
        type="textarea"
        :rows="12"
        placeholder="粘贴 JSON 配置以导入..."
      />
      <template #footer>
        <span class="dialog-footer">
          <el-button class="apple-btn" @click="downloadJsonFile">下载 JSON 文件</el-button>
          <el-button type="primary" class="apple-btn primary-btn" @click="handleDoImport">确认导入</el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 操作审计日志抽屉 -->
    <AuditDrawer v-model="showAuditDrawer" />

    <!-- 版本与热更新中心 -->
    <UpdateModal v-model="showUpdateModal" @updated="silentCheckUpdate" />
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Upload, Document, Refresh, Edit, Delete } from '@element-plus/icons-vue'
import { useServerStore } from '../store/server'
import { getMetrics, deleteServer, importServers, checkHealth, checkUpdate, ServerItem } from '../api'
import ServerConfig from './ServerConfig.vue'
import AuditDrawer from '../components/AuditDrawer.vue'
import AppIcon from '../components/AppIcon.vue'
import UpdateModal from '../components/UpdateModal.vue'

const router = useRouter()
const serverStore = useServerStore()

const loading = ref(false)
const refreshing = ref(false)
const showConfigModal = ref(false)
const editingServer = ref<ServerItem | null>(null)
const showImportExportModal = ref(false)
const importExportText = ref('')
const showAuditDrawer = ref(false)
const showUpdateModal = ref(false)
const appVersion = ref('1.0.0')
const hasAvailableUpdate = ref(false)

const serverStatus = ref<Record<string, { online: boolean; latency?: string; metrics?: any }>>({})
let pollTimer: any = null
let isRefreshingMetrics = false
let isUnmounted = false

const formatBytes = (bytes: number) => {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

const getProgressColor = (val: number) => {
  if (val > 85) return '#cf222e'
  if (val > 70) return '#b45309'
  return '#1f883d'
}

const getMetricTextColor = (val: number) => {
  if (val > 85) return 'var(--status-danger)'
  if (val > 70) return 'var(--status-warn)'
  return 'var(--status-ok)'
}

const handleHeaderMouseDown = (e: MouseEvent) => {
  if ((e.target as HTMLElement).closest('button, .el-button, input, select, .el-select, a, .clickable, .el-tag, .el-dropdown')) {
    return
  }
  if ((window as any).webkit?.messageHandlers?.windowDragHandler) {
    ;(window as any).webkit.messageHandlers.windowDragHandler.postMessage('drag')
  }
}

const handleHeaderDblClick = (e: MouseEvent) => {
  if ((e.target as HTMLElement).closest('button, .el-button, input, select, .el-select, a, .clickable, .el-tag, .el-dropdown')) {
    return
  }
  if ((window as any).webkit?.messageHandlers?.windowZoomHandler) {
    ;(window as any).webkit.messageHandlers.windowZoomHandler.postMessage('zoom')
  }
}

const loadData = async () => {
  loading.value = true
  try {
    await serverStore.loadServers()
    await refreshMetrics()
  } catch (err: any) {
    console.error('加载列表失败', err)
  } finally {
    loading.value = false
  }
}

const refreshMetrics = async () => {
  if (isRefreshingMetrics || isUnmounted) return
  isRefreshingMetrics = true
  try {
    if (serverStore.servers.length === 0) {
      try {
        await serverStore.loadServers()
      } catch (_) {}
    }
    if (isUnmounted) return

    await Promise.allSettled(
      serverStore.servers.map(async (s) => {
        try {
          const res: any = await getMetrics(s.id)
          if (isUnmounted) return
          serverStatus.value[s.id] = {
            online: true,
            latency: res.latency,
            metrics: res.data
          }
        } catch (_err: any) {
          if (isUnmounted) return
          serverStatus.value[s.id] = {
            online: false
          }
        }
      })
    )
  } finally {
    isRefreshingMetrics = false
  }
}

const silentCheckUpdate = async () => {
  try {
    const h: any = await checkHealth()
    if (h?.version) {
      appVersion.value = h.frontendVersion || h.version
    }
    const u: any = await checkUpdate()
    if (!isUnmounted && u?.data) {
      hasAvailableUpdate.value = Boolean(u.data.hasCoreUpdate || u.data.hasFrontendUpdate)
    }
  } catch (_) {
    // 离线或无 Releases 时静默跳过
  }
}

const refreshAll = async () => {
  refreshing.value = true
  await refreshMetrics()
  refreshing.value = false
  ElMessage.success('已刷新最新状态')
}

const handleAddServer = () => {
  editingServer.value = null
  showConfigModal.value = true
}

const handleEditServer = (s: ServerItem) => {
  editingServer.value = { ...s }
  showConfigModal.value = true
}

const handleDeleteServer = async (s: ServerItem) => {
  try {
    await ElMessageBox.confirm(
      `确定要删除服务器 [${s.name}] (${s.host}) 吗？该操作不会影响目标服务器上的任何实际服务。`,
      '删除确认',
      {
        confirmButtonText: '确定删除',
        cancelButtonText: '取消',
        type: 'warning'
      }
    )
    await deleteServer(s.id)
    ElMessage.success('删除成功')
    await serverStore.loadServers()
  } catch (err: any) {
    if (err !== 'cancel') {
      ElMessage.error(err.message || '删除失败')
    }
  }
}

const handleConfigSuccess = () => {
  showConfigModal.value = false
  loadData()
}

const goToDetail = (id: string) => {
  router.push(`/server/${id}`)
}

const handleImportExport = () => {
  importExportText.value = JSON.stringify(serverStore.servers, null, 2)
  showImportExportModal.value = true
}

const downloadJsonFile = () => {
  const blob = new Blob([importExportText.value], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `monitor-servers-${new Date().toISOString().slice(0, 10)}.json`
  a.click()
  URL.revokeObjectURL(url)
}

const handleDoImport = async () => {
  try {
    const list = JSON.parse(importExportText.value)
    if (!Array.isArray(list)) {
      ElMessage.error('JSON 格式必须为数组')
      return
    }
    await importServers(list)
    ElMessage.success('导入配置成功')
    showImportExportModal.value = false
    loadData()
  } catch (err: any) {
    ElMessage.error('解析或导入失败: ' + err.message)
  }
}

onMounted(() => {
  loadData()
  silentCheckUpdate()
  pollTimer = setInterval(refreshMetrics, 8000)
})

onBeforeUnmount(() => {
  isUnmounted = true
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<style scoped>
.apple-shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background-color: var(--bg-canvas);
}

.apple-topbar {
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
  padding: 0 24px 0 88px;
  user-select: none;
  gap: 12px;
}

.toolbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.brand {
  display: flex;
  align-items: center;
  gap: 8px;
}

.brand-mark {
  width: 26px;
  height: 26px;
  border-radius: 7px;
  background: var(--accent-primary);
  color: var(--accent-on-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.brand-text {
  font-weight: 600;
  font-size: 14.5px;
  color: var(--ink-primary);
  letter-spacing: -0.01em;
  white-space: nowrap;
}

.network-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: var(--status-ok-bg);
  color: var(--status-ok);
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
}

.status-indicator {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--status-ok);
}

.count-pill {
  display: inline-flex;
  align-items: center;
  background: var(--bg-hover);
  color: var(--ink-secondary);
  padding: 4px 10px;
  border-radius: var(--radius-pill);
  font-size: 12px;
  font-weight: 500;
  white-space: nowrap;
}

.toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.version-pill {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 11px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--border-hairline);
  background: var(--bg-surface);
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.16s ease;
}

.version-pill:hover {
  border-color: var(--border-strong);
  color: var(--ink-primary);
}

.update-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--accent-primary);
}

.apple-btn {
  height: 32px;
  padding: 0 13px;
  font-size: 13px;
}

.primary-btn {
  background: var(--accent-primary) !important;
  border-color: var(--accent-primary) !important;
  color: var(--accent-on-primary) !important;
}

.primary-btn:hover {
  background: var(--accent-primary-hover) !important;
  border-color: var(--accent-primary-hover) !important;
}

.apple-content {
  flex: 1;
  padding: 24px 28px;
  max-width: 1520px;
  width: 100%;
  margin: 0 auto;
}

/* 空状态 */
.empty-stage {
  display: flex;
  justify-content: center;
  align-items: center;
  padding: 56px 0;
}

.empty-card {
  background: var(--bg-surface);
  border-radius: var(--radius-lg);
  border: 1px solid var(--border-hairline);
  box-shadow: var(--shadow-card);
  max-width: 580px;
  width: 100%;
  padding: 40px 32px;
  text-align: center;
}

.empty-icon-wrap {
  width: 64px;
  height: 64px;
  border-radius: 16px;
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  display: flex;
  align-items: center;
  justify-content: center;
  margin: 0 auto 18px;
}

.empty-title {
  font-size: 20px;
  font-weight: 600;
  color: var(--ink-primary);
  margin-bottom: 10px;
}

.empty-desc {
  font-size: 13.5px;
  color: var(--ink-secondary);
  line-height: 1.65;
  margin-bottom: 24px;
}

.empty-actions {
  display: flex;
  justify-content: center;
  gap: 10px;
  margin-bottom: 24px;
}

.empty-note {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 14px 16px;
  text-align: left;
  font-size: 13px;
}

.note-icon {
  color: var(--accent-primary);
  margin-top: 2px;
}

.note-title {
  font-weight: 600;
  color: var(--ink-primary);
  margin-bottom: 3px;
}

.note-desc {
  color: var(--ink-secondary);
  line-height: 1.55;
}

/* 服务器卡片网格 */
.server-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(368px, 1fr));
  gap: 16px;
}

.server-card {
  background: var(--bg-surface);
  border-radius: var(--radius-lg);
  border: 1px solid var(--border-hairline);
  box-shadow: var(--shadow-card);
  padding: 18px;
  cursor: pointer;
  transition: border-color 0.16s ease, box-shadow 0.16s ease, transform 0.16s ease;
  display: flex;
  flex-direction: column;
}

.server-card:hover {
  transform: translateY(-2px);
  box-shadow: var(--shadow-hover);
  border-color: var(--border-strong);
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
}

.status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--ink-muted);
}

.status-dot.online {
  background: var(--status-ok);
}

.status-dot.offline {
  background: var(--status-danger);
}

.status-dot.checking {
  background: var(--status-warn);
}

.server-name {
  font-size: 15.5px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.host-pill {
  font-family: var(--font-mono);
  font-size: 12px;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
  padding: 3px 9px;
  border-radius: var(--radius-pill);
  flex-shrink: 0;
}

.server-meta-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}

.meta-tag {
  font-size: 12px;
  color: var(--ink-secondary);
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.os-tag {
  background: var(--bg-subtle);
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  font-weight: 500;
}

.latency-tag {
  color: var(--status-ok);
  font-weight: 500;
}

.offline-tag {
  color: var(--status-danger);
  font-weight: 500;
}

/* 去嵌套的轻底色指标分区 */
.metrics-section {
  background: var(--bg-subtle);
  border-radius: var(--radius-md);
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 11px;
  margin-bottom: 14px;
}

.metric-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  margin-bottom: 5px;
}

.metric-name {
  color: var(--ink-secondary);
  font-weight: 500;
}

.metric-val {
  font-weight: 600;
  font-size: 12.5px;
}

.sub-size {
  font-weight: 400;
  color: var(--ink-muted);
  font-size: 11.5px;
}

.progress-track {
  height: 5px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.08);
  overflow: hidden;
}

.progress-bar {
  height: 100%;
  border-radius: 999px;
  transition: width 0.3s ease, background-color 0.3s ease;
}

.card-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: auto;
  padding-top: 12px;
  border-top: 1px solid var(--border-hairline);
  gap: 8px;
}

.docker-capsule {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  padding: 3px 10px;
  border-radius: var(--radius-pill);
  font-weight: 500;
}

.docker-active {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.docker-idle {
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.docker-none {
  background: var(--bg-subtle);
  color: var(--ink-muted);
}

.footer-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.icon-btn {
  border-radius: 50% !important;
}

@media (max-width: 960px) {
  .apple-topbar {
    padding: 8px 16px;
    height: auto;
    flex-wrap: wrap;
  }
  .network-pill {
    display: none;
  }
  .apple-content {
    padding: 16px;
  }
  .server-grid {
    grid-template-columns: 1fr;
  }
}
</style>
