<template>
  <div class="mac-app-wrapper">
    <!-- 顶格通栏 macOS 原生风格工具栏 (无缝贴合顶端，左上角 88px 预留系统交通灯) -->
    <header class="mac-toolbar" @mousedown="handleHeaderMouseDown" @dblclick="handleHeaderDblClick">
      <div class="toolbar-left">
        <!-- 品牌标识 -->
        <div class="brand">
          <span class="brand-icon">⚡</span>
          <span class="brand-text">Multi-Server Monitor</span>
        </div>

        <!-- 本机 VPN 状态指示胶囊 -->
        <div class="vpn-status-badge">
          <span class="pulse-dot"></span>
          <span class="badge-text">本机网络直通 (VPN / 内网直连)</span>
        </div>

        <!-- 主机数量统计胶囊 -->
        <div class="host-count-badge">
          {{ serverStore.servers.length }} 台受控主机
        </div>
      </div>

      <!-- 右侧单行紧凑对齐胶囊操作按钮 (绝不换行) -->
      <div class="toolbar-right">
        <el-button type="primary" class="mac-capsule-btn primary-capsule" :icon="Plus" @click="handleAddServer">
          添加服务器
        </el-button>
        <el-button class="mac-capsule-btn" :icon="Upload" @click="handleImportExport">
          导入 / 导出
        </el-button>
        <el-button class="mac-capsule-btn" :icon="Document" @click="showAuditDrawer = true">
          审计日志
        </el-button>
        <el-button class="mac-capsule-btn" :icon="Refresh" :loading="refreshing" @click="refreshAll">
          刷新
        </el-button>
      </div>
    </header>

    <!-- 主工作区内容 -->
    <main class="mac-content">
      <!-- 尚无服务器时的优雅空状态卡片 -->
      <div v-if="!loading && serverStore.servers.length === 0" class="mac-empty-container">
        <div class="mac-empty-card">
          <div class="empty-icon-circle">
            <el-icon :size="48"><Platform /></el-icon>
          </div>
          <h2 class="empty-title">尚未接入受控服务器</h2>
          <p class="empty-desc">
            免装任何 Agent 探针，直接通过标准 SSH 协议即可实时监控 CPU、内存、存储、Docker 容器与镜像、以及备份目录。
          </p>
          <div class="empty-actions">
            <el-button type="primary" size="large" class="mac-capsule-btn primary-capsule" :icon="Plus" @click="handleAddServer">
              立即添加第一台服务器
            </el-button>
            <el-button size="large" class="mac-capsule-btn" :icon="Upload" @click="handleImportExport">
              导入已有配置
            </el-button>
          </div>
          <div class="empty-tip-card">
            <div class="tip-title">💡 内网 VPN 直连说明</div>
            <div class="tip-desc">
              本系统完全运行在您本机网络上。只要您已连接对应内网 VPN，直接输入目标内网 IP（例如 <code>192.168.1.100</code>）及 SSH 账号密码或私钥即可快速连通。
            </div>
          </div>
        </div>
      </div>

      <!-- 有服务器时的多卡片列表网格 -->
      <div v-else v-loading="loading" class="server-grid">
        <div
          v-for="s in serverStore.servers"
          :key="s.id"
          class="server-card"
          @click="goToDetail(s.id)"
        >
          <!-- 卡片头部：状态灯、服务器名、IP端口胶囊 -->
          <div class="card-header">
            <div class="header-left">
              <span
                class="status-dot"
                :class="{
                  'online': serverStatus[s.id]?.online,
                  'offline': serverStatus[s.id] && !serverStatus[s.id]?.online,
                  'checking': !serverStatus[s.id]
                }"
              />
              <span class="server-name" :title="s.name">{{ s.name }}</span>
            </div>
            <div class="header-right">
              <span class="host-pill">{{ s.host }}:{{ s.port }}</span>
            </div>
          </div>

          <!-- 副标题：用户、操作系统、延迟 -->
          <div class="server-meta-row">
            <span class="meta-tag"><i class="meta-icon">👤</i> {{ s.user }}</span>
            <span v-if="serverStatus[s.id]?.metrics?.os" class="meta-tag os-tag">
              {{ serverStatus[s.id]?.metrics?.os }}
            </span>
            <span v-if="serverStatus[s.id]?.latency" class="meta-tag latency-tag">
              ⚡ {{ serverStatus[s.id]?.latency }}
            </span>
            <span v-else-if="serverStatus[s.id]?.online === false" class="meta-tag offline-tag">
              连接离线
            </span>
          </div>

          <!-- 资源概览进度条 (CPU、内存、磁盘) -->
          <div class="metrics-block">
            <!-- CPU 占用 -->
            <div class="metric-item">
              <div class="metric-header">
                <span class="metric-name">CPU 占用</span>
                <span class="metric-val" :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.cpu?.usagePercent || 0) }">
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

            <!-- 内存使用 -->
            <div class="metric-item">
              <div class="metric-header">
                <span class="metric-name">内存使用</span>
                <span class="metric-val" :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.memory?.usagePercent || 0) }">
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

            <!-- 根磁盘 / -->
            <div v-if="serverStatus[s.id]?.metrics?.disks?.length" class="metric-item">
              <div class="metric-header">
                <span class="metric-name">根磁盘 /</span>
                <span class="metric-val" :style="{ color: getMetricTextColor(serverStatus[s.id]?.metrics?.disks[0]?.usagePercent || 0) }">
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

          <!-- 卡片底部：Docker 容器状态胶囊与运维操作 -->
          <div class="card-footer" @click.stop>
            <div class="footer-badges">
              <span
                v-if="serverStatus[s.id]?.metrics?.dockerTotal !== undefined"
                class="docker-capsule"
                :class="serverStatus[s.id]?.metrics?.dockerRun > 0 ? 'docker-active' : 'docker-idle'"
              >
                <template v-if="(serverStatus[s.id]?.metrics?.dockerImages ?? 0) > 0">
                  🐳 容器 {{ serverStatus[s.id]?.metrics?.dockerRun }}/{{ serverStatus[s.id]?.metrics?.dockerTotal }} · 镜像 {{ serverStatus[s.id]?.metrics?.dockerImages }}
                </template>
                <template v-else>
                  🐳 Docker: {{ serverStatus[s.id]?.metrics?.dockerRun }} / {{ serverStatus[s.id]?.metrics?.dockerTotal }}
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
                class="card-action-btn"
                @click.stop="goToDetail(s.id)"
              >
                进入控制台
              </el-button>
              <el-button
                size="small"
                class="card-icon-btn"
                :icon="Edit"
                circle
                title="编辑配置"
                @click.stop="handleEditServer(s)"
              />
              <el-button
                size="small"
                type="danger"
                plain
                class="card-icon-btn"
                :icon="Delete"
                circle
                title="删除服务器"
                @click.stop="handleDeleteServer(s)"
              />
            </div>
          </div>
        </div>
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
        description="您可以将配置导出为标准的 JSON 文件保存在本地。配置保存在您的本地中，绝不上云。"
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
          <el-button class="mac-capsule-btn" @click="downloadJsonFile">下载 JSON 文件</el-button>
          <el-button type="primary" class="mac-capsule-btn primary-capsule" @click="handleDoImport">确认导入</el-button>
        </span>
      </template>
    </el-dialog>

    <!-- 操作审计日志抽屉 -->
    <AuditDrawer v-model="showAuditDrawer" />
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Upload, Document, Refresh, Edit, Delete, Platform } from '@element-plus/icons-vue'
import { useServerStore } from '../store/server'
import { getMetrics, deleteServer, importServers, ServerItem } from '../api'
import ServerConfig from './ServerConfig.vue'
import AuditDrawer from '../components/AuditDrawer.vue'

const router = useRouter()
const serverStore = useServerStore()

const loading = ref(false)
const refreshing = ref(false)
const showConfigModal = ref(false)
const editingServer = ref<ServerItem | null>(null)
const showImportExportModal = ref(false)
const importExportText = ref('')
const showAuditDrawer = ref(false)

const serverStatus = ref<Record<string, { online: boolean, latency?: string, metrics?: any }>>({})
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
  if (val > 85) return '#f43f5e'
  if (val > 70) return '#f59e0b'
  return '#10b981'
}

const getMetricTextColor = (val: number) => {
  if (val > 85) return '#e11d48'
  if (val > 70) return '#d97706'
  return '#059669'
}

const handleHeaderMouseDown = (e: MouseEvent) => {
  if ((e.target as HTMLElement).closest('button, .el-button, input, select, .el-select, a, .clickable, .el-tag, .el-dropdown')) {
    return
  }
  if ((window as any).webkit?.messageHandlers?.windowDragHandler) {
    (window as any).webkit.messageHandlers.windowDragHandler.postMessage('drag')
  }
}

const handleHeaderDblClick = (e: MouseEvent) => {
  if ((e.target as HTMLElement).closest('button, .el-button, input, select, .el-select, a, .clickable, .el-tag, .el-dropdown')) {
    return
  }
  if ((window as any).webkit?.messageHandlers?.windowZoomHandler) {
    (window as any).webkit.messageHandlers.windowZoomHandler.postMessage('zoom')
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
  a.download = `monitor-servers-${new Date().toISOString().slice(0,10)}.json`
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
  pollTimer = setInterval(refreshMetrics, 8000)
})

onBeforeUnmount(() => {
  isUnmounted = true
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<style scoped>
.mac-app-wrapper {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background-color: #f8fafc;
}

/* 顶格通栏 macOS 工具栏，无缝贴合顶端，88px 间距给系统红黄绿交通灯留位 */
.mac-toolbar {
  height: 52px;
  min-height: 52px;
  position: sticky;
  top: 0;
  z-index: 100;
  display: flex;
  justify-content: space-between;
  align-items: center;
  background: rgba(255, 255, 255, 0.88);
  backdrop-filter: blur(25px) saturate(180%);
  -webkit-backdrop-filter: blur(25px) saturate(180%);
  border-bottom: 1px solid rgba(0, 0, 0, 0.08);
  padding: 0 24px 0 88px;
  user-select: none;
  cursor: default;
}

.toolbar-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

.brand {
  display: flex;
  align-items: center;
  gap: 6px;
}

.brand-icon {
  font-size: 18px;
}

.brand-text {
  font-weight: 700;
  font-size: 15px;
  color: #0f172a;
  letter-spacing: -0.3px;
}

.vpn-status-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: rgba(16, 185, 129, 0.1);
  color: #059669;
  border: 1px solid rgba(16, 185, 129, 0.25);
  padding: 4px 12px;
  border-radius: 20px;
  font-size: 12px;
  font-weight: 500;
}

.pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #10b981;
  box-shadow: 0 0 6px rgba(16, 185, 129, 0.8);
  animation: pulse-ring 2s infinite;
}

@keyframes pulse-ring {
  0% { transform: scale(0.95); box-shadow: 0 0 0 0 rgba(16, 185, 129, 0.7); }
  70% { transform: scale(1.05); box-shadow: 0 0 0 5px rgba(16, 185, 129, 0); }
  100% { transform: scale(0.95); box-shadow: 0 0 0 0 rgba(16, 185, 129, 0); }
}

.host-count-badge {
  display: inline-flex;
  align-items: center;
  background: rgba(0, 0, 0, 0.04);
  color: #475569;
  padding: 4px 10px;
  border-radius: 20px;
  font-size: 12px;
  font-weight: 500;
  border: 1px solid rgba(0, 0, 0, 0.06);
}

.toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: nowrap;
}

/* 现代 macOS 胶囊按钮 */
.mac-capsule-btn {
  border-radius: 20px !important;
  font-weight: 500;
  height: 32px;
  padding: 0 14px;
  font-size: 13px;
  transition: all 0.2s cubic-bezier(0.4, 0, 0.2, 1);
  border: 1px solid rgba(0, 0, 0, 0.1);
  background: rgba(255, 255, 255, 0.95);
  color: #1e293b;
}

.mac-capsule-btn:hover {
  background: #f1f5f9;
  border-color: #cbd5e1;
  transform: translateY(-1px);
}

.primary-capsule {
  background: #0071e3 !important;
  border-color: #0071e3 !important;
  color: #ffffff !important;
  box-shadow: 0 2px 6px rgba(0, 113, 227, 0.25);
}

.primary-capsule:hover {
  background: #0077ed !important;
  border-color: #0077ed !important;
  box-shadow: 0 4px 10px rgba(0, 113, 227, 0.35);
}

/* 主工作区 */
.mac-content {
  flex: 1;
  padding: 24px 32px;
  max-width: 1560px;
  width: 100%;
  margin: 0 auto;
}

/* 优雅空状态卡片 */
.mac-empty-container {
  display: flex;
  justify-content: center;
  align-items: center;
  padding: 60px 0;
}

.mac-empty-card {
  background: #ffffff;
  border-radius: 20px;
  border: 1px solid #e2e8f0;
  box-shadow: 0 10px 30px rgba(0, 0, 0, 0.04);
  max-width: 620px;
  width: 100%;
  padding: 44px 36px;
  text-align: center;
}

.empty-icon-circle {
  width: 88px;
  height: 88px;
  border-radius: 24px;
  background: linear-gradient(135deg, #e0f2fe, #bae6fd);
  color: #0284c7;
  display: flex;
  align-items: center;
  justify-content: center;
  margin: 0 auto 20px;
}

.empty-title {
  font-size: 21px;
  font-weight: 700;
  color: #0f172a;
  margin-bottom: 12px;
}

.empty-desc {
  font-size: 14px;
  color: #64748b;
  line-height: 1.6;
  margin-bottom: 28px;
}

.empty-actions {
  display: flex;
  justify-content: center;
  gap: 12px;
  margin-bottom: 28px;
}

.empty-tip-card {
  background: #f8fafc;
  border: 1px dashed #cbd5e1;
  border-radius: 12px;
  padding: 16px 20px;
  text-align: left;
  font-size: 13px;
}

.tip-title {
  font-weight: 600;
  color: #334155;
  margin-bottom: 4px;
}

.tip-desc {
  color: #64748b;
  line-height: 1.5;
}

/* 多卡片列表网格 */
.server-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(380px, 1fr));
  gap: 20px;
}

.server-card {
  background: #ffffff;
  border-radius: 16px;
  border: 1px solid #e2e8f0;
  box-shadow: 0 4px 14px rgba(0, 0, 0, 0.03);
  padding: 20px;
  cursor: pointer;
  transition: all 0.22s cubic-bezier(0.4, 0, 0.2, 1);
  display: flex;
  flex-direction: column;
}

.server-card:hover {
  transform: translateY(-3px);
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.08);
  border-color: #cbd5e1;
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.status-dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #94a3b8;
}

.status-dot.online {
  background: #10b981;
  box-shadow: 0 0 8px rgba(16, 185, 129, 0.6);
}

.status-dot.offline {
  background: #ef4444;
}

.status-dot.checking {
  background: #f59e0b;
}

.server-name {
  font-size: 16px;
  font-weight: 700;
  color: #1e293b;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.host-pill {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  background: #f1f5f9;
  color: #475569;
  padding: 3px 8px;
  border-radius: 12px;
  border: 1px solid #e2e8f0;
}

.server-meta-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.meta-tag {
  font-size: 12px;
  color: #64748b;
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.meta-icon {
  font-style: normal;
}

.os-tag {
  background: #f1f5f9;
  padding: 2px 8px;
  border-radius: 6px;
  color: #334155;
  font-weight: 500;
}

.latency-tag {
  color: #059669;
  font-weight: 500;
}

.offline-tag {
  color: #ef4444;
  font-weight: 500;
}

/* 指标块 */
.metrics-block {
  background: #f8fafc;
  border-radius: 12px;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-bottom: 16px;
  border: 1px solid #f1f5f9;
}

.metric-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  margin-bottom: 5px;
}

.metric-name {
  color: #64748b;
  font-weight: 500;
}

.metric-val {
  font-weight: 700;
  font-size: 13px;
}

.sub-size {
  font-weight: 400;
  color: #94a3b8;
  font-size: 11px;
}

.progress-track {
  height: 6px;
  border-radius: 3px;
  background: #e2e8f0;
  overflow: hidden;
}

.progress-bar {
  height: 100%;
  border-radius: 3px;
  transition: width 0.3s ease, background-color 0.3s ease;
}

/* 卡片底部 */
.card-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: auto;
  padding-top: 12px;
  border-top: 1px solid #f1f5f9;
}

.footer-badges {
  display: flex;
  align-items: center;
}

.docker-capsule {
  font-size: 12px;
  padding: 3px 10px;
  border-radius: 14px;
  font-weight: 500;
}

.docker-active {
  background: #ecfdf5;
  color: #059669;
  border: 1px solid #a7f3d0;
}

.docker-idle {
  background: #f1f5f9;
  color: #64748b;
  border: 1px solid #e2e8f0;
}

.docker-none {
  background: #f8fafc;
  color: #94a3b8;
  border: 1px solid #e2e8f0;
}

.footer-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.card-action-btn {
  border-radius: 16px !important;
  font-weight: 500;
  font-size: 12px;
}

.card-icon-btn {
  border-radius: 50% !important;
}
</style>
