<template>
  <el-drawer
    v-model="drawerVisible"
    :title="drawerTitle"
    size="88%"
    direction="rtl"
    destroy-on-close
    class="nginx-drawer"
  >
    <!-- 自定义抽屉头部栏 -->
    <template #header>
      <div class="nginx-header-box">
        <div class="header-left">
          <span class="nginx-logo-icon">🌐</span>
          <span class="header-main-title">Nginx 配置文件与站点虚拟主机管理</span>
          <span class="server-badge">{{ serverName || serverHost }}</span>
        </div>

        <div class="header-right">
          <!-- nginx -t 语法自检状态徽标 -->
          <el-tooltip
            v-if="syntaxStatus"
            :content="syntaxStatus.output"
            placement="bottom"
            effect="dark"
            raw-content
          >
            <span
              class="syntax-pill"
              :class="syntaxStatus.ok ? 'syntax-ok' : 'syntax-warn'"
            >
              <span class="syntax-dot"></span>
              {{ syntaxStatus.ok ? '✅ nginx -t 语法测试通过' : '⚠️ nginx -t 语法存在警告/错误' }}
            </span>
          </el-tooltip>

          <el-button
            size="small"
            class="mac-refresh-btn"
            :loading="loadingConfigs"
            @click="loadConfigs"
          >
            重新探测配置
          </el-button>
        </div>
      </div>
    </template>

    <!-- 主体区域：左侧目录树，右侧代码预览 -->
    <div class="nginx-drawer-body" v-loading="loadingConfigs">
      <!-- 左侧边栏：文件列表与分类 -->
      <aside class="sidebar-pane">
        <div class="sidebar-filter">
          <el-input
            v-model="searchQuery"
            size="small"
            placeholder="搜索配置或虚拟主机..."
            clearable
            class="filter-input"
          />
        </div>

        <div class="file-groups-scroll">
          <div v-if="filteredGroups.length === 0" class="empty-files">
            <span v-if="files.length === 0">未探测到任何 .conf 配置文件</span>
            <span v-else>无匹配文件</span>
          </div>

          <div
            v-for="grp in filteredGroups"
            :key="grp.name"
            class="group-section"
          >
            <div class="group-header">
              <span class="group-icon">{{ getGroupIcon(grp.name) }}</span>
              <span class="group-name">{{ grp.name }}</span>
              <span class="group-count">{{ grp.files.length }}</span>
            </div>

            <div class="group-file-list">
              <div
                v-for="item in grp.files"
                :key="item.path"
                class="file-item-row"
                :class="{ active: currentPath === item.path }"
                @click="selectFile(item.path)"
              >
                <div class="file-name-cell">
                  <span class="file-icon">📄</span>
                  <span class="file-name" :title="item.name">{{ item.name }}</span>
                </div>
                <div class="file-meta-cell">
                  <span class="file-size">{{ item.sizeHuman }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </aside>

      <!-- 右侧主体：代码高亮展示区 -->
      <main class="editor-pane" v-loading="loadingContent">
        <!-- 代码区顶部工具栏 -->
        <div class="editor-toolbar">
          <div class="file-path-info">
            <span class="path-tag">路径:</span>
            <span class="path-text" :title="currentPath">{{ currentPath || '未选择配置文件' }}</span>
            <span v-if="fileContent" class="file-stat-pill">
              {{ fileContent.lines }} 行 · {{ formatBytes(fileContent.size) }}
            </span>
          </div>

          <div class="editor-actions">
            <el-input
              v-model="codeSearch"
              size="small"
              placeholder="文件内查找..."
              clearable
              style="width: 160px; margin-right: 8px;"
            />
            <el-button
              size="small"
              type="primary"
              class="copy-btn"
              @click="handleCopyContent"
              :disabled="!fileContent?.content"
            >
              复制配置内容
            </el-button>
          </div>
        </div>

        <!-- 代码内容视窗 (带行号与高亮) -->
        <div class="code-viewport" ref="codeViewportRef">
          <div v-if="!currentPath" class="no-selection">
            <div class="no-sel-icon">📑</div>
            <div class="no-sel-text">请在左侧列表中点击选择要查看的 Nginx 配置文件</div>
          </div>
          <div v-else-if="renderedLines.length === 0 && !loadingContent" class="no-selection">
            <div class="no-sel-text font-muted">文件内容为空</div>
          </div>
          <table v-else class="code-table">
            <tbody>
              <tr
                v-for="line in renderedLines"
                :key="line.num"
                class="code-row"
                :class="{ 'highlight-row': line.matchesSearch }"
              >
                <td class="line-number">{{ line.num }}</td>
                <td class="line-text">
                  <pre><code v-html="line.html"></code></pre>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </main>
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick } from 'vue'
import { ElMessage } from 'element-plus'
import {
  getNginxConfigs,
  getNginxConfigContent,
  type NginxConfigFile,
  type NginxSyntaxResult,
  type NginxFileContent
} from '../api'

const props = defineProps<{
  modelValue: boolean
  serverId: string
  serverName?: string
  serverHost?: string
}>()

const emit = defineEmits(['update:modelValue'])

const drawerVisible = computed({
  get: () => props.modelValue,
  set: (val) => emit('update:modelValue', val)
})

const drawerTitle = computed(() => `Nginx 配置管理器 - ${props.serverName || props.serverHost || ''}`)

const loadingConfigs = ref(false)
const loadingContent = ref(false)
const files = ref<NginxConfigFile[]>([])
const syntaxStatus = ref<NginxSyntaxResult | null>(null)
const mainConfigPath = ref('')
const currentPath = ref('')
const fileContent = ref<NginxFileContent | null>(null)
const searchQuery = ref('')
const codeSearch = ref('')
const codeViewportRef = ref<HTMLElement | null>(null)

const getGroupIcon = (name: string) => {
  if (name.includes('主配置')) return '👑'
  if (name.includes('虚拟主机') || name.includes('vhost')) return '🌐'
  if (name.includes('conf.d') || name.includes('模块')) return '📦'
  if (name.includes('站点') || name.includes('sites')) return '🏠'
  return '📁'
}

const formatBytes = (bytes: number): string => {
  if (bytes === 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

// 按分类组织文件
const groupedFiles = computed(() => {
  const map = new Map<string, NginxConfigFile[]>()
  files.value.forEach(f => {
    const grp = f.group || '通用子配置'
    if (!map.has(grp)) {
      map.set(grp, [])
    }
    map.get(grp)!.push(f)
  })

  const res: { name: string; files: NginxConfigFile[] }[] = []
  for (const [name, list] of map.entries()) {
    res.push({ name, files: list })
  }
  return res
})

// 根据搜索关键词过滤
const filteredGroups = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return groupedFiles.value

  return groupedFiles.value
    .map(grp => ({
      name: grp.name,
      files: grp.files.filter(f => f.name.toLowerCase().includes(q) || f.path.toLowerCase().includes(q))
    }))
    .filter(grp => grp.files.length > 0)
})

// 加载配置拓扑
const loadConfigs = async () => {
  if (!props.serverId) return
  loadingConfigs.value = true
  try {
    const res: any = await getNginxConfigs(props.serverId)
    if (res.data) {
      files.value = res.data.files || []
      syntaxStatus.value = res.data.syntax || null
      mainConfigPath.value = res.data.mainConfig || ''

      // 默认选择主配置文件或第一个文件
      if (!currentPath.value && files.value.length > 0) {
        const defaultFile = files.value.find(f => f.group === '主配置文件') || files.value[0]
        selectFile(defaultFile.path)
      } else if (currentPath.value) {
        selectFile(currentPath.value)
      }
    }
  } catch (err: any) {
    ElMessage.error(`探测 Nginx 配置失败: ${err.message}`)
  } finally {
    loadingConfigs.value = false
  }
}

// 选中某个配置文件
const selectFile = async (path: string) => {
  if (!path || !props.serverId) return
  currentPath.value = path
  loadingContent.value = true
  try {
    const res: any = await getNginxConfigContent(props.serverId, path)
    if (res.data) {
      fileContent.value = res.data
    }
  } catch (err: any) {
    ElMessage.error(`加载配置内容失败: ${err.message}`)
    fileContent.value = null
  } finally {
    loadingContent.value = false
    nextTick(() => {
      if (codeViewportRef.value) {
        codeViewportRef.value.scrollTop = 0
      }
    })
  }
}

// 复制配置内容
const handleCopyContent = () => {
  if (!fileContent.value?.content) return
  navigator.clipboard.writeText(fileContent.value.content)
  ElMessage.success('已复制 Nginx 配置内容到剪贴板')
}

// 转义 HTML 字符
const escapeHtml = (str: string) => {
  return str
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#039;')
}

// 简单的 Nginx 语法高亮
const highlightNginxSyntax = (raw: string, searchKey: string) => {
  let safe = escapeHtml(raw)

  // 处理注释
  if (safe.trim().startsWith('#')) {
    return `<span class="token-comment">${safe}</span>`
  }

  // 关键字与指令
  safe = safe.replace(
    /\b(server|location|listen|server_name|root|index|proxy_pass|proxy_set_header|include|ssl_certificate|ssl_certificate_key|upstream|events|http|error_log|access_log|fastcgi_pass|try_files|rewrite|return)\b/g,
    '<span class="token-keyword">$1</span>'
  )

  // 变量 $host, $remote_addr
  safe = safe.replace(/(\$[a-zA-Z0-9_]+)/g, '<span class="token-variable">$1</span>')

  // IP 与端口
  safe = safe.replace(/\b(\d{1,3}(?:\.\d{1,3}){3}|localhost)(:\d+)?\b/g, '<span class="token-number">$1$2</span>')

  // 搜索关键词高亮
  if (searchKey) {
    const regex = new RegExp(`(${escapeRegExp(searchKey)})`, 'gi')
    safe = safe.replace(regex, '<mark class="search-match">$1</mark>')
  }

  return safe
}

const escapeRegExp = (str: string) => str.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

// 格式化渲染行
const renderedLines = computed(() => {
  if (!fileContent.value?.content) return []
  const q = codeSearch.value.trim()
  const lines = fileContent.value.content.split('\n')
  return lines.map((text, idx) => {
    const matches = q ? text.toLowerCase().includes(q.toLowerCase()) : false
    return {
      num: idx + 1,
      text,
      html: highlightNginxSyntax(text, q),
      matchesSearch: matches
    }
  })
})

watch(
  () => props.modelValue,
  (val) => {
    if (val && props.serverId) {
      loadConfigs()
    }
  }
)
</script>

<style scoped>
.nginx-drawer :deep(.el-drawer__header) {
  margin-bottom: 0;
  padding: 14px 20px;
  border-bottom: 1px solid var(--border-hairline);
  background-color: var(--bg-subtle);
}

.nginx-drawer :deep(.el-drawer__body) {
  padding: 0;
  overflow: hidden;
}

.nginx-header-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 10px;
}

.nginx-logo-icon {
  font-size: 20px;
}

.header-main-title {
  font-size: 16px;
  font-weight: 700;
  color: var(--ink-primary);
}

.server-badge {
  font-size: 12px;
  font-weight: 600;
  color: var(--accent-primary);
  background: var(--accent-primary-soft);
  padding: 2px 8px;
  border-radius: 6px;
  border: 1px solid var(--border-strong);
}

.header-right {
  display: flex;
  align-items: center;
  gap: 12px;
}

.syntax-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 600;
  padding: 4px 10px;
  border-radius: 20px;
  cursor: help;
  transition: all 0.2s;
}

.syntax-ok {
  background: var(--status-ok-bg);
  color: var(--status-ok);
  border: 1px solid var(--status-ok-border);
}

.syntax-warn {
  background: var(--status-danger-bg);
  color: var(--status-danger);
  border: 1px solid var(--status-danger-border);
}

.syntax-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background-color: currentColor;
}

.mac-refresh-btn {
  border-radius: 8px;
  background: var(--bg-surface);
  border: 1px solid var(--border-strong);
  font-weight: 500;
  color: var(--ink-secondary);
}

.nginx-drawer-body {
  display: flex;
  height: 100%;
  background: #0f172a;
}

/* 左侧边栏 */
.sidebar-pane {
  width: 320px;
  min-width: 260px;
  background: #1e293b;
  border-right: 1px solid #334155;
  display: flex;
  flex-direction: column;
}

.sidebar-filter {
  padding: 12px;
  border-bottom: 1px solid #334155;
}

.filter-input :deep(.el-input__wrapper) {
  background: #0f172a;
  box-shadow: none;
  border: 1px solid #475569;
  color: #f1f5f9;
}

.file-groups-scroll {
  flex: 1;
  overflow-y: auto;
  padding: 8px 0;
}

.group-section {
  margin-bottom: 12px;
}

.group-header {
  display: flex;
  align-items: center;
  padding: 6px 14px;
  font-size: 11px;
  font-weight: 700;
  color: #94a3b8;
  text-transform: uppercase;
  letter-spacing: 0.5px;
}

.group-icon {
  margin-right: 6px;
  font-size: 13px;
}

.group-name {
  flex: 1;
}

.group-count {
  background: #334155;
  color: #cbd5e1;
  padding: 1px 6px;
  border-radius: 10px;
  font-size: 10px;
}

.group-file-list {
  display: flex;
  flex-direction: column;
}

.file-item-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 7px 14px 7px 22px;
  cursor: pointer;
  transition: all 0.15s ease;
  border-left: 3px solid transparent;
}

.file-item-row:hover {
  background: #334155;
}

.file-item-row.active {
  background: rgba(14, 165, 233, 0.15);
  border-left-color: #38bdf8;
}

.file-name-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  overflow: hidden;
}

.file-icon {
  font-size: 14px;
  flex-shrink: 0;
}

.file-name {
  font-size: 13px;
  color: #e2e8f0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.file-item-row.active .file-name {
  color: #38bdf8;
  font-weight: 600;
}

.file-meta-cell {
  flex-shrink: 0;
  margin-left: 6px;
}

.file-size {
  font-size: 11px;
  color: #64748b;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.empty-files {
  padding: 30px 14px;
  text-align: center;
  font-size: 12px;
  color: #64748b;
}

/* 右侧代码展示区 */
.editor-pane {
  flex: 1;
  display: flex;
  flex-direction: column;
  background: #090d16;
  overflow: hidden;
}

.editor-toolbar {
  height: 44px;
  background: #111827;
  border-bottom: 1px solid #1f2937;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 16px;
}

.file-path-info {
  display: flex;
  align-items: center;
  gap: 8px;
  overflow: hidden;
}

.path-tag {
  font-size: 11px;
  color: #9ca3af;
  font-weight: 600;
}

.path-text {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  color: #38bdf8;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.file-stat-pill {
  background: #1f2937;
  border: 1px solid #374151;
  color: #9ca3af;
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 4px;
  flex-shrink: 0;
}

.editor-actions {
  display: flex;
  align-items: center;
  flex-shrink: 0;
}

.copy-btn {
  border-radius: 6px;
  font-weight: 500;
  font-size: 12px;
}

.code-viewport {
  flex: 1;
  overflow: auto;
  background: #090d16;
  font-family: 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 13px;
  line-height: 20px;
}

.code-table {
  width: 100%;
  border-collapse: collapse;
}

.code-row {
  transition: background 0.1s;
}

.code-row:hover {
  background: rgba(255, 255, 255, 0.04);
}

.code-row.highlight-row {
  background: rgba(245, 158, 11, 0.18);
}

.line-number {
  width: 45px;
  min-width: 45px;
  text-align: right;
  padding: 1px 12px 1px 6px;
  color: #475569;
  user-select: none;
  font-size: 12px;
  vertical-align: top;
  border-right: 1px solid #1e293b;
}

.line-text {
  padding: 1px 12px;
  vertical-align: top;
  white-space: pre-wrap;
  word-break: break-all;
}

.line-text pre {
  margin: 0;
  padding: 0;
  font-family: inherit;
  font-size: inherit;
  color: #cbd5e1;
}

/* 语法高亮样式 */
:deep(.token-comment) {
  color: #64748b;
  font-style: italic;
}

:deep(.token-keyword) {
  color: #f43f5e;
  font-weight: 600;
}

:deep(.token-variable) {
  color: #a855f7;
}

:deep(.token-number) {
  color: #38bdf8;
}

:deep(.search-match) {
  background: #f59e0b;
  color: #000000;
  font-weight: 700;
  border-radius: 2px;
  padding: 0 2px;
}

.no-selection {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 100%;
  padding: 60px 20px;
  color: #64748b;
}

.no-sel-icon {
  font-size: 40px;
  margin-bottom: 12px;
}

.no-sel-text {
  font-size: 14px;
}
</style>
