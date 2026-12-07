<template>
  <el-drawer
    v-model="drawerVisible"
    size="680px"
    destroy-on-close
    append-to-body
  >
    <template #header>
      <div class="drawer-header-bar">
        <span class="drawer-title">容器配置详情 · {{ containerName || detail?.name || '' }}</span>
        <el-button
          v-if="containerId"
          size="small"
          type="primary"
          plain
          @click="handleOpenLogs"
        >
          查看 / 下载宿主机日志
        </el-button>
      </div>
    </template>
    <div v-if="loading" class="inspect-skeleton">
      <el-skeleton :rows="8" animated />
    </div>

    <div v-else-if="errorMsg" class="inspect-error">
      <el-alert :title="errorMsg" type="error" :closable="false" show-icon />
      <el-button size="small" class="apple-btn" style="margin-top: 12px;" @click="loadDetail">重新加载</el-button>
    </div>

    <div v-else-if="detail" class="inspect-body">
      <!-- 顶部状态摘要条 -->
      <div class="summary-strip tabular-nums">
        <div class="sum-cell">
          <span class="sum-k">运行状态</span>
          <span class="sum-v">
            <span class="state-pill" :class="detail.state.running ? 'ok' : 'muted'">
              {{ detail.state.status }}
            </span>
          </span>
        </div>
        <div class="sum-cell">
          <span class="sum-k">主进程 PID</span>
          <span class="sum-v mono-val">{{ detail.state.pid || '-' }}</span>
        </div>
        <div class="sum-cell">
          <span class="sum-k">重启次数</span>
          <span class="sum-v">{{ detail.state.restartCount }}</span>
        </div>
        <div class="sum-cell">
          <span class="sum-k">重启策略</span>
          <span class="sum-v mono-val">{{ detail.hostConfig.restartPolicy || 'no' }}</span>
        </div>
        <div class="sum-cell">
          <span class="sum-k">网络模式</span>
          <span class="sum-v mono-val">{{ detail.hostConfig.networkMode || '-' }}</span>
        </div>
        <div class="sum-cell">
          <span class="sum-k">架构 / 驱动</span>
          <span class="sum-v mono-val">{{ detail.platform || 'linux' }} / {{ detail.driver || '-' }}</span>
        </div>
      </div>

      <!-- 分类视图切换 -->
      <div class="inspect-tabs">
        <button
          v-for="tab in tabs"
          :key="tab.key"
          type="button"
          class="itab-btn tabular-nums"
          :class="{ active: activeSection === tab.key }"
          @click="activeSection = tab.key"
        >
          {{ tab.label }}
          <span v-if="tab.count !== undefined" class="itab-count">{{ tab.count }}</span>
        </button>
      </div>

      <!-- 1. 概览与启动 -->
      <div v-show="activeSection === 'overview'" class="section-pane">
        <div class="kv-card">
          <div class="kv-row">
            <span class="kv-k">容器名称</span>
            <span class="kv-v mono-val">{{ detail.name }}</span>
          </div>
          <div class="kv-row">
            <span class="kv-k">完整 ID</span>
            <span class="kv-v mono-val break-all">{{ detail.id }}</span>
          </div>
          <div class="kv-row">
            <span class="kv-k">使用镜像</span>
            <span class="kv-v mono-val break-all">{{ detail.image }}</span>
          </div>
          <div class="kv-row">
            <span class="kv-k">主机名 / 用户</span>
            <span class="kv-v mono-val">{{ detail.config.hostname || '-' }} / {{ detail.config.user || 'root(默认)' }}</span>
          </div>
          <div class="kv-row">
            <span class="kv-k">工作目录</span>
            <span class="kv-v mono-val">{{ detail.config.workingDir || '/' }}</span>
          </div>
          <div class="kv-row">
            <span class="kv-k">Entrypoint</span>
            <span class="kv-v mono-val break-all">{{ detail.config.entrypoint.length ? detail.config.entrypoint.join(' ') : '-' }}</span>
          </div>
          <div class="kv-row">
            <span class="kv-k">Cmd 启动命令</span>
            <span class="kv-v mono-val break-all">{{ detail.config.cmd.length ? detail.config.cmd.join(' ') : '-' }}</span>
          </div>
          <div class="kv-row">
            <span class="kv-k">特权 / 日志驱动</span>
            <span class="kv-v mono-val">{{ detail.hostConfig.privileged ? 'Privileged (特权)' : '标准隔离' }} · {{ detail.hostConfig.logDriver || 'json-file' }}</span>
          </div>
          <div v-if="detail.logPath" class="kv-row">
            <span class="kv-k">宿主机 LogPath</span>
            <span class="kv-v mono-val break-all">{{ settingsStore.maskPath(detail.logPath) }}</span>
          </div>
          <div class="kv-row">
            <span class="kv-k">启动时间</span>
            <span class="kv-v mono-val tabular-nums">{{ formatIsoTime(detail.state.startedAt) }}</span>
          </div>
        </div>

        <div class="sub-block">
          <div class="sub-title">标签 (Labels)</div>
          <div v-if="labelEntries.length === 0" class="empty-hint">暂无容器标签</div>
          <div v-else class="kv-card compact">
            <div v-for="[k, v] in labelEntries" :key="k" class="kv-row">
              <span class="kv-k mono-val">{{ k }}</span>
              <span class="kv-v mono-val break-all">{{ v }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- 2. 环境变量 -->
      <div v-show="activeSection === 'env'" class="section-pane">
        <div class="env-toolbar">
          <el-input
            v-model="envFilter"
            size="small"
            placeholder="过滤环境变量名或值..."
            clearable
            style="flex: 1;"
          />
          <el-button size="small" class="apple-btn" :disabled="settingsStore.hideSensitive" @click="showSecrets = !showSecrets">
            <AppIcon :name="showSecrets && !settingsStore.hideSensitive ? 'eye-off' : 'eye'" :size="14" />
            <span style="margin-left: 5px;">
              {{ settingsStore.hideSensitive ? '全局隐私模式已锁定隐藏' : (showSecrets ? '隐藏敏感值' : '显示敏感值') }}
            </span>
          </el-button>
        </div>

        <el-table :data="filteredEnvs" size="small" stripe style="width: 100%;">
          <el-table-column prop="key" label="变量名 (KEY)" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono-val" style="font-weight: 600;">{{ row.key }}</span>
            </template>
          </el-table-column>
          <el-table-column label="变量值 (VALUE)" min-width="260">
            <template #default="{ row }">
              <span class="mono-val break-all" :class="{ 'secret-masked': row.sensitive && (!showSecrets || settingsStore.hideSensitive) }">
                {{ row.sensitive && (!showSecrets || settingsStore.hideSensitive) ? row.maskedValue : row.value }}
              </span>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <!-- 3. 网络与端口 -->
      <div v-show="activeSection === 'network'" class="section-pane">
        <div class="sub-block">
          <div class="sub-title">端口映射</div>
          <el-table v-if="detail.ports.length > 0" :data="detail.ports" size="small" stripe>
            <el-table-column prop="containerPort" label="容器端口" width="140">
              <template #default="{ row }">
                <span class="mono-val">{{ row.containerPort }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="hostIp" label="宿主机绑定 IP" width="160">
              <template #default="{ row }">
                <span class="mono-val">{{ settingsStore.hideSensitive ? settingsStore.maskNetworkAddr(row.hostIp) : row.hostIp }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="hostPort" label="宿主机端口" min-width="140">
              <template #default="{ row }">
                <span class="mono-val tabular-nums">{{ row.hostPort }}</span>
              </template>
            </el-table-column>
          </el-table>
          <div v-else class="empty-hint">未暴露或映射宿主机端口</div>
        </div>

        <div class="sub-block" style="margin-top: 16px;">
          <div class="sub-title">已接入 Docker 网络</div>
          <el-table v-if="detail.networks.length > 0" :data="detail.networks" size="small" stripe>
            <el-table-column prop="name" label="网络名称" min-width="130">
              <template #default="{ row }">
                <span class="mono-val" style="font-weight: 600;">{{ row.name }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="ipAddress" label="容器 IP" width="140">
              <template #default="{ row }">
                <span class="mono-val tabular-nums">{{ row.ipAddress ? settingsStore.maskNetworkAddr(row.ipAddress) : '-' }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="gateway" label="网关" width="130">
              <template #default="{ row }">
                <span class="mono-val tabular-nums">{{ row.gateway ? settingsStore.maskNetworkAddr(row.gateway) : '-' }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="macAddress" label="MAC 地址" min-width="150">
              <template #default="{ row }">
                <span class="mono-val tabular-nums">{{ row.macAddress ? (settingsStore.hideSensitive ? '••:••:••:••:••:••' : row.macAddress) : '-' }}</span>
              </template>
            </el-table-column>
          </el-table>
          <div v-else class="empty-hint">无独立网络接口信息（可能为 host 模式）</div>
        </div>
      </div>

      <!-- 4. 挂载卷 -->
      <div v-show="activeSection === 'mounts'" class="section-pane">
        <el-table v-if="detail.mounts.length > 0" :data="detail.mounts" size="small" stripe>
          <el-table-column prop="type" label="类型" width="84">
            <template #default="{ row }">
              <span class="pill-gray">{{ row.type }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="source" label="宿主机路径 / 卷名" min-width="200" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono-val">{{ row.name ? `${row.name} (${settingsStore.maskPath(row.source)})` : settingsStore.maskPath(row.source) }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="destination" label="容器内路径" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono-val">{{ row.destination }}</span>
            </template>
          </el-table-column>
          <el-table-column label="权限" width="76">
            <template #default="{ row }">
              <span :class="row.rw ? 'pill-ok' : 'pill-warn'">{{ row.rw ? '读写' : '只读' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="96" align="right">
            <template #default="{ row }">
              <el-button
                v-if="row.source && row.source.startsWith('/')"
                size="small"
                type="primary"
                link
                @click="handleOpenMountDir(row.source)"
              >
                打开目录
              </el-button>
            </template>
          </el-table-column>
        </el-table>
        <div v-else class="empty-hint">该容器未配置宿主机目录或数据卷挂载</div>
      </div>
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { inspectContainer, ContainerInspectDetail } from '../api'
import { useSettingsStore } from '../store/settings'
import AppIcon from './AppIcon.vue'

const settingsStore = useSettingsStore()

const props = defineProps<{
  modelValue: boolean
  serverId: string
  containerId: string
  containerName?: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'open-host-dir', target: { dirPath: string; highlightPath?: string }): void
  (e: 'open-logs', containerId: string, containerName: string): void
}>()

const resolveHostMountTarget = (src: string): { dirPath: string; highlightPath?: string } => {
  const clean = (src || '').trim().replace(/\/+$/, '')
  if (!clean) return { dirPath: '/' }
  if (/\.(log|out|err|conf|yml|yaml|json|xml|crt|key|pem|txt|sh)$/i.test(clean)) {
    const idx = clean.lastIndexOf('/')
    return {
      dirPath: idx > 0 ? clean.slice(0, idx) : '/',
      highlightPath: clean
    }
  }
  return { dirPath: clean }
}

const handleOpenMountDir = (source: string) => {
  drawerVisible.value = false
  emit('open-host-dir', resolveHostMountTarget(source))
}

const handleOpenLogs = () => {
  const cid = props.containerId || detail.value?.id || ''
  const cname = props.containerName || detail.value?.name || cid
  drawerVisible.value = false
  emit('open-logs', cid, cname)
}

const drawerVisible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v)
})

const loading = ref(false)
const errorMsg = ref('')
const detail = ref<ContainerInspectDetail | null>(null)
const activeSection = ref<'overview' | 'env' | 'network' | 'mounts'>('overview')
const envFilter = ref('')
const showSecrets = ref(false)

const tabs = computed(() => [
  { key: 'overview' as const, label: '概览与启动' },
  { key: 'env' as const, label: '环境变量', count: detail.value?.config.env.length ?? 0 },
  { key: 'network' as const, label: '网络与端口', count: (detail.value?.ports.length ?? 0) + (detail.value?.networks.length ?? 0) },
  { key: 'mounts' as const, label: '挂载卷', count: detail.value?.mounts.length ?? 0 }
])

const labelEntries = computed(() => {
  const labels = detail.value?.config.labels || {}
  return Object.entries(labels).sort(([a], [b]) => a.localeCompare(b))
})

const filteredEnvs = computed(() => {
  const list = detail.value?.config.env || []
  const kw = envFilter.value.trim().toLowerCase()
  if (!kw) return list
  return list.filter((e) =>
    e.key.toLowerCase().includes(kw) ||
    (!e.sensitive || showSecrets.value ? e.value.toLowerCase().includes(kw) : false)
  )
})

const formatIsoTime = (iso?: string) => {
  if (!iso || iso.startsWith('0001-01-01')) return '-'
  const d = new Date(iso)
  if (isNaN(d.getTime())) return iso
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

const loadDetail = async () => {
  if (!props.serverId || !props.containerId) return
  loading.value = true
  errorMsg.value = ''
  detail.value = null
  try {
    const res: any = await inspectContainer(props.serverId, props.containerId)
    detail.value = res.data || null
  } catch (err: any) {
    errorMsg.value = err.message || '读取容器配置详情失败'
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.modelValue, props.containerId],
  ([visible]) => {
    if (visible && props.containerId) {
      activeSection.value = 'overview'
      envFilter.value = ''
      showSecrets.value = false
      loadDetail()
    }
  }
)
</script>

<style scoped>
.drawer-header-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
  padding-right: 12px;
}

.drawer-title {
  font-size: 15px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inspect-skeleton,
.inspect-error {
  padding: 12px 4px;
}

.inspect-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.summary-strip {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  padding: 12px 14px;
}

.sum-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.sum-k {
  font-size: 11px;
  color: var(--ink-muted);
}

.sum-v {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inspect-tabs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  background: var(--bg-subtle);
  padding: 3px;
  border-radius: var(--radius-md);
  width: fit-content;
}

.itab-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: none;
  background: transparent;
  padding: 6px 12px;
  border-radius: 7px;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ink-secondary);
  cursor: pointer;
  transition: all 0.14s ease;
}

.itab-btn.active {
  background: var(--bg-surface);
  color: var(--ink-primary);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08);
  font-weight: 600;
}

.itab-count {
  font-size: 11px;
  padding: 0 6px;
  border-radius: var(--radius-pill);
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}

.kv-card {
  border: 1px solid var(--border-hairline);
  border-radius: var(--radius-md);
  background: var(--bg-surface);
  overflow: hidden;
}

.kv-row {
  display: grid;
  grid-template-columns: 140px 1fr;
  gap: 12px;
  padding: 9px 12px;
  font-size: 12.5px;
  border-bottom: 1px solid var(--border-hairline);
  align-items: start;
}

.kv-row:last-child {
  border-bottom: none;
}

.kv-card.compact .kv-row {
  grid-template-columns: 220px 1fr;
  padding: 7px 12px;
  font-size: 12px;
}

.kv-k {
  color: var(--ink-secondary);
  font-weight: 500;
}

.kv-v {
  color: var(--ink-primary);
}

.break-all {
  word-break: break-all;
}

.mono-val {
  font-family: var(--font-mono);
}

.sub-block {
  margin-top: 12px;
}

.sub-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-primary);
  margin-bottom: 8px;
}

.env-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
}

.secret-masked {
  color: var(--ink-muted);
  letter-spacing: 0.08em;
}

.empty-hint {
  font-size: 12.5px;
  color: var(--ink-muted);
  background: var(--bg-subtle);
  padding: 16px;
  border-radius: var(--radius-md);
  text-align: center;
}

.state-pill {
  display: inline-flex;
  align-items: center;
  padding: 1px 8px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 600;
}

.state-pill.ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.state-pill.muted {
  background: var(--bg-hover);
  color: var(--ink-secondary);
}

.pill-ok {
  display: inline-block;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 600;
  background: var(--status-ok-bg);
  color: var(--status-ok);
}

.pill-warn {
  display: inline-block;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 600;
  background: var(--status-warn-bg);
  color: var(--status-warn);
}

.pill-gray {
  display: inline-block;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  font-weight: 500;
  background: var(--bg-subtle);
  color: var(--ink-secondary);
}
</style>
