<template>
  <el-dialog
    v-model="dialogVisible"
    :width="isFullscreen ? '98vw' : `${dialogWidth}px`"
    :fullscreen="isFullscreen"
    top="4vh"
    draggable
    class="logs-dialog"
    destroy-on-close
  >
    <!-- 自定义可拖拽头部与全屏按钮 -->
    <template #header>
      <div class="dialog-header-custom">
        <div class="header-title-box">
          <span class="header-icon">{{ logMode === 'host' ? '🖥️' : '📑' }}</span>
          <span class="header-title-text">
            {{ logMode === 'host' ? `宿主机实时日志: ${serviceName || serviceType} (${currentHostLogName || '日志追踪'})` : `容器实时日志: ${containerName || containerId}` }}
          </span>
          <span class="drag-hint" title="可按住头部在屏幕任意拖动">✥ 可拖拽</span>
          <span v-if="!isFullscreen" class="size-hint" title="边框与右下角均可拉伸缩放">
            ⤡ {{ dialogWidth }} × {{ dialogHeight }}px
          </span>
        </div>
        <div class="header-actions">
          <el-button
            size="small"
            class="header-tool-btn"
            :title="isFullscreen ? '还原窗口' : '最大化全屏'"
            @click="isFullscreen = !isFullscreen"
          >
            {{ isFullscreen ? '◱ 还原' : '⛶ 全屏' }}
          </el-button>
        </div>
      </div>
    </template>

    <!-- 顶部极客控制栏 -->
    <div class="logs-toolbar">
      <div class="toolbar-left">
        <!-- 宿主机日志文件下拉切换 -->
        <el-select
          v-if="logMode === 'host' && hostLogFiles.length > 0"
          v-model="currentHostLogPath"
          size="small"
          style="width: 175px; margin-right: 6px;"
          @change="handleHostLogChange"
        >
          <el-option
            v-for="item in hostLogFiles"
            :key="item.path"
            :label="`${item.name} (${item.sizeHuman})`"
            :value="item.path"
          />
        </el-select>

        <el-select v-model="tailLines" size="small" style="width: 115px;" @change="handleTailChange">
          <el-option label="最新 100 行" :value="100" />
          <el-option label="最新 200 行" :value="200" />
          <el-option label="最新 500 行" :value="500" />
          <el-option label="最新 1000 行" :value="1000" />
        </el-select>

        <!-- 用户自定义静默休眠时长设置 -->
        <el-select
          v-model="idleTimeout"
          size="small"
          style="width: 155px; margin-left: 6px;"
          @change="resetIdleTimer"
        >
          <el-option label="⏱ 1分钟休眠 (推荐)" :value="60" />
          <el-option label="⏱ 3分钟休眠" :value="180" />
          <el-option label="⏱ 5分钟休眠" :value="300" />
          <el-option label="⏱ 持续追踪 (不休眠)" :value="0" />
        </el-select>

        <!-- 日志级别快捷过滤芯片 -->
        <div class="level-chips">
          <span
            class="lvl-chip"
            :class="{ active: levelFilter === 'all' }"
            @click="levelFilter = 'all'"
          >
            全部
          </span>
          <span
            class="lvl-chip chip-error"
            :class="{ active: levelFilter === 'error' }"
            @click="levelFilter = 'error'"
          >
            ● ERROR <span v-if="stats.err" class="count-badge">({{ stats.err }})</span>
          </span>
          <span
            class="lvl-chip chip-warn"
            :class="{ active: levelFilter === 'warn' }"
            @click="levelFilter = 'warn'"
          >
            ● WARN <span v-if="stats.warn" class="count-badge">({{ stats.warn }})</span>
          </span>
          <span
            class="lvl-chip chip-info"
            :class="{ active: levelFilter === 'info' }"
            @click="levelFilter = 'info'"
          >
            ● INFO <span v-if="stats.info" class="count-badge">({{ stats.info }})</span>
          </span>
        </div>

        <SearchHistoryInput
          v-model="searchKeyword"
          history-key="container_logs"
          placeholder="关键词即时过滤高亮..."
          style="width: 190px; margin-left: 6px;"
        />
      </div>

      <div class="toolbar-right">
        <span v-if="selectedBlockId" class="selected-status-pill">
          聚焦第 #{{ selectedBlockId }} 块
          <button class="clear-select-btn" @click="selectedBlockId = null">✕ 取消</button>
        </span>
        <el-button
          size="small"
          :type="autoScroll ? 'primary' : 'default'"
          plain
          @click="toggleAutoScroll"
        >
          {{ autoScroll ? '⬇ 跟随滚动' : '⏸ 暂停滚屏' }}
        </el-button>
        <el-button size="small" @click="clearLogs">清屏</el-button>
        <el-button size="small" type="primary" plain @click="copyLogs">全部复制</el-button>
      </div>
    </div>

    <!-- 实时状态与服务器资源保护横幅 -->
    <div class="stream-status-bar" :class="connectionStatus">
      <template v-if="connectionStatus === 'connected'">
        <div class="status-left">
          <span class="live-dot pulse"></span>
          <span class="status-text">实时流式追踪中 (Docker Logs -f)</span>
          <span v-if="idleTimeout > 0" class="idle-hint">
            · 若连续 {{ remainingIdleSeconds }}s 无新日志将自动挂起断开以释放服务器资源
          </span>
        </div>
        <el-button size="small" link type="warning" @click="disconnectManually">
          挂起断开
        </el-button>
      </template>

      <template v-else-if="connectionStatus === 'idle'">
        <div class="status-left">
          <span class="idle-dot"></span>
          <span class="status-text">已自动挂起断开（远端追踪进程已关闭，服务器资源 0 占用）</span>
        </div>
        <el-button size="small" type="primary" class="reconnect-btn" :loading="connecting" @click="connectWebSocket">
          ⚡️ 立即重新连接
        </el-button>
      </template>

      <template v-else>
        <div class="status-left">
          <span class="offline-dot"></span>
          <span class="status-text">连接已断开</span>
        </div>
        <el-button size="small" type="primary" class="reconnect-btn" :loading="connecting" @click="connectWebSocket">
          重新连接
        </el-button>
      </template>
    </div>

    <!-- 终端日志输出视窗 (严格受限高度，100% 严禁溢出顶出弹窗) -->
    <div
      ref="logContainer"
      class="log-viewer"
      :style="{ height: `${viewerHeight}px` }"
      @scroll="handleScroll"
    >
      <div v-if="connecting && !logs" class="loading-box">
        <el-icon class="is-loading"><Loading /></el-icon> 正在与目标服务器建立实时日志隧道...
      </div>
      <div v-else-if="filteredBlocks.length > 0" class="log-content-blocks">
        <!-- 每一个日志事件块 -->
        <div
          v-for="block in filteredBlocks"
          :key="block.id"
          class="log-block"
          :class="[
            `block-${block.level}`,
            { 'is-selected': selectedBlockId === block.id }
          ]"
          @click="selectBlock(block.id)"
        >
          <!-- 选定高亮锁定时的发光顶部控制条 -->
          <div v-if="selectedBlockId === block.id" class="block-floating-bar" @click.stop>
            <div class="block-bar-left">
              <span class="block-tag-badge">#块 {{ block.id }}</span>
              <span class="block-lines-badge">{{ block.rawLines.length }} 行</span>
              <span v-if="block.level === 'error'" class="block-badge-err">⚠️ 异常块</span>
              <span v-else-if="block.level === 'warn'" class="block-badge-warn">⚡️ 警告块</span>
              <span v-else class="block-badge-info">ℹ️ 正常段落</span>
            </div>
            <div class="block-bar-right">
              <button class="block-copy-btn" @click="copyBlock(block)">
                📋 复制本段
              </button>
              <button class="block-close-btn" title="取消锁定高亮" @click="selectedBlockId = null">
                ✕ 取消聚焦
              </button>
            </div>
          </div>

          <!-- 段落内的具体日志行 -->
          <div
            v-for="(line, idx) in block.rawLines"
            :key="idx"
            class="log-row"
            :class="getRowClass(line)"
            v-html="renderLineHtml(line)"
          />
        </div>
      </div>
      <div v-else class="empty-log-hint">
        (暂无日志输出或已被关键词/级别过滤)
      </div>
    </div>

    <!-- 右侧边框拉伸手柄 (横向调宽) -->
    <div
      v-if="!isFullscreen"
      class="resize-edge resize-edge-right"
      title="按住鼠标左右拖拉调整宽度"
      @mousedown="startResize('right', $event)"
    />

    <!-- 底部边框拉伸手柄 (纵向调高) -->
    <div
      v-if="!isFullscreen"
      class="resize-edge resize-edge-bottom"
      title="按住鼠标上下拖拉调整高度"
      @mousedown="startResize('bottom', $event)"
    />

    <!-- 右下角原生缩放拉伸握把手柄 (双向同时自由缩放) -->
    <div
      v-if="!isFullscreen"
      class="resize-corner resize-corner-br"
      title="按住鼠标任意自由缩放（双击恢复默认尺寸）"
      @mousedown="startResize('both', $event)"
      @dblclick="resetDefaultSize"
    >
      <svg viewBox="0 0 16 16" width="13" height="13" fill="currentColor">
        <path d="M14 14H12V12H14V14ZM14 10H12V8H14V10ZM10 14H8V12H10V14ZM14 6H12V4H14V6ZM10 10H8V8H10V10ZM6 14H4V12H6V14Z" opacity="0.7"/>
      </svg>
    </div>

    <!-- 拖拽缩放过程中的全局透明事件捕获遮罩 (防止鼠标穿透与选中文本) -->
    <teleport to="body">
      <div
        v-if="isResizing"
        class="resizing-global-overlay"
        :style="{ cursor: resizeCursor }"
      />
    </teleport>

    <!-- 拖拽缩放过程中的即时尺寸指示器 -->
    <div v-if="isResizing" class="resize-indicator-toast">
      {{ dialogWidth }} × {{ dialogHeight }} px
    </div>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch, onBeforeUnmount, nextTick } from 'vue'
import { ElMessage } from 'element-plus'
import { Loading } from '@element-plus/icons-vue'
import { getServiceLogsList, getHostLogsWsUrl, type ServiceLogFile } from '../api'
import { getBridgeBaseUrl } from '../api/client'
import SearchHistoryInput from './SearchHistoryInput.vue'

interface Props {
  modelValue: boolean
  serverId: string
  containerId?: string
  containerName?: string
  logMode?: 'docker' | 'host'
  serviceType?: string
  serviceName?: string
  hostLogPath?: string
}

const props = withDefaults(defineProps<Props>(), {
  containerId: '',
  containerName: '',
  logMode: 'docker',
  serviceType: 'nginx',
  serviceName: '',
  hostLogPath: ''
})

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
}>()

const hostLogFiles = ref<ServiceLogFile[]>([])
const currentHostLogPath = ref('')
const currentHostLogName = computed(() => {
  const f = hostLogFiles.value.find(item => item.path === currentHostLogPath.value)
  return f ? f.name : (currentHostLogPath.value.split('/').pop() || '')
})

const fetchHostLogFiles = async () => {
  if (!props.serverId) return
  try {
    const res: any = await getServiceLogsList(props.serverId, props.serviceType || 'nginx')
    hostLogFiles.value = res.data || []
    if (hostLogFiles.value.length > 0) {
      if (!currentHostLogPath.value || !hostLogFiles.value.some(f => f.path === currentHostLogPath.value)) {
        currentHostLogPath.value = props.hostLogPath || hostLogFiles.value[0].path
      }
    } else if (props.hostLogPath) {
      currentHostLogPath.value = props.hostLogPath
    }
    connectWebSocket()
  } catch (err: any) {
    ElMessage.error(`探测宿主机服务日志失败: ${err.message}`)
  }
}

const handleHostLogChange = () => {
  logs.value = ''
  selectedBlockId.value = null
  connectWebSocket()
}

const dialogVisible = computed({
  get: () => props.modelValue,
  set: (val) => emit('update:modelValue', val)
})

const isFullscreen = ref(false)
const levelFilter = ref<'all' | 'error' | 'warn' | 'info'>('all')

// 窗口尺寸记忆与自适应计算
const getInitialWidth = () => {
  try {
    const saved = localStorage.getItem('container_logs_size')
    if (saved) {
      const parsed = JSON.parse(saved)
      if (parsed.width) return Math.min(window.innerWidth - 40, Math.max(760, parsed.width))
    }
  } catch (_) {}
  return Math.min(1280, Math.max(860, Math.floor(window.innerWidth * 0.85)))
}

const getInitialHeight = () => {
  try {
    const saved = localStorage.getItem('container_logs_size')
    if (saved) {
      const parsed = JSON.parse(saved)
      if (parsed.height) return Math.min(window.innerHeight - 80, Math.max(460, parsed.height))
    }
  } catch (_) {}
  return Math.min(640, Math.max(460, Math.floor(window.innerHeight * 0.70)))
}

const dialogWidth = ref(getInitialWidth())
const dialogHeight = ref(getInitialHeight())
const isResizing = ref(false)
const resizeCursor = ref('default')

// 终端日志视窗的精准绝对高度：杜绝一切溢出顶出弹窗底部的可能
const viewerHeight = computed(() => {
  if (isFullscreen.value) {
    return Math.max(300, window.innerHeight - 200)
  }
  return Math.max(260, dialogHeight.value - 165)
})

const resetDefaultSize = () => {
  dialogWidth.value = Math.min(1280, Math.floor(window.innerWidth * 0.85))
  dialogHeight.value = Math.min(640, Math.floor(window.innerHeight * 0.70))
  try {
    localStorage.removeItem('container_logs_size')
  } catch (_) {}
  ElMessage.info('已恢复默认窗口尺寸')
}

// 全向原生自由拖拽拉伸引擎 (基于实时 DOM 物理测量与 rAF 刷新率对齐)
type ResizeDirection = 'right' | 'bottom' | 'both'

const startResize = (dir: ResizeDirection, e: MouseEvent) => {
  e.preventDefault()
  e.stopPropagation()

  const dialogEl = document.querySelector('.el-dialog.logs-dialog') as HTMLElement | null
  const rect = dialogEl ? dialogEl.getBoundingClientRect() : null

  // 关键：以当前屏幕上真实渲染的 DOM 物理像素为基准，彻底消除任何状态脱节跳变！
  const startW = rect ? Math.round(rect.width) : dialogWidth.value
  const startH = rect ? Math.round(rect.height) : dialogHeight.value
  const startX = e.clientX
  const startY = e.clientY

  isResizing.value = true
  resizeCursor.value = dir === 'right' ? 'ew-resize' : dir === 'bottom' ? 'ns-resize' : 'nwse-resize'

  dialogWidth.value = startW
  dialogHeight.value = startH

  let rafId: number | null = null
  let pendingW = startW
  let pendingH = startH

  const maxW = Math.max(760, window.innerWidth - 30)
  const minW = Math.min(760, window.innerWidth - 40)
  const maxH = Math.max(460, window.innerHeight - 60)
  const minH = 400

  const onMouseMove = (moveEvent: MouseEvent) => {
    const dx = moveEvent.clientX - startX
    const dy = moveEvent.clientY - startY

    if (dir === 'right' || dir === 'both') {
      pendingW = Math.max(minW, Math.min(maxW, Math.round(startW + dx * 2)))
    }
    if (dir === 'bottom' || dir === 'both') {
      pendingH = Math.max(minH, Math.min(maxH, Math.round(startH + dy)))
    }

    if (!rafId) {
      rafId = requestAnimationFrame(() => {
        dialogWidth.value = pendingW
        dialogHeight.value = pendingH
        rafId = null
      })
    }
  }

  const onMouseUp = () => {
    if (rafId) {
      cancelAnimationFrame(rafId)
      rafId = null
    }
    dialogWidth.value = pendingW
    dialogHeight.value = pendingH
    isResizing.value = false

    window.removeEventListener('mousemove', onMouseMove)
    window.removeEventListener('mouseup', onMouseUp)

    try {
      localStorage.setItem('container_logs_size', JSON.stringify({
        width: dialogWidth.value,
        height: dialogHeight.value
      }))
    } catch (_) {}
  }

  window.addEventListener('mousemove', onMouseMove, { passive: true })
  window.addEventListener('mouseup', onMouseUp)
}

// 日志数据流与长连接
const logs = ref('')
const connecting = ref(false)
const connectionStatus = ref<'connected' | 'idle' | 'disconnected'>('disconnected')
const tailLines = ref(200)
const idleTimeout = ref(60) // 默认 1 分钟自动休眠断开，彻底释放服务器端资源
const searchKeyword = ref('')
const autoScroll = ref(true)
const logContainer = ref<HTMLElement | null>(null)
const selectedBlockId = ref<number | null>(null)

let ws: WebSocket | null = null
let idleTicker: any = null
let lastLogTime = Date.now()
const remainingIdleSeconds = ref(60)

const MAX_LOG_LENGTH = 160000 // 最大字符缓冲区保护

// 智能日志块数据模型
interface LogBlock {
  id: number
  level: 'error' | 'warn' | 'info' | 'debug' | 'trace' | 'normal'
  rawLines: string[]
  rawText: string
  hasStack: boolean
}

// 智能分块识别：将多行堆栈、JSON 数据与主日志行聚合为独立逻辑块
const parsedLogBlocks = computed<LogBlock[]>(() => {
  if (!logs.value) return []
  const rawLines = logs.value.split('\n')
  const blocks: LogBlock[] = []
  let currentBlock: LogBlock | null = null
  let blockIdCounter = 1

  const isNewBlockStart = (line: string): boolean => {
    if (!line.trim()) return false
    // 明确属于异常堆栈的延续行（不开启新块）
    if (/^\s*(?:at\s+|Caused by:|\.{3}\s+\d+\s+more|Suppressed:)/.test(line)) {
      return false
    }
    // 匹配日志起始特征（时间戳、方括号、级别标头）
    if (/^\[?\d{4}[-/.]\d{2}[-/.]\d{2}/.test(line)) return true
    if (/^[A-Za-z]{3}\s+\d{1,2}\s+\d{2}:\d{2}:\d{2}/.test(line)) return true
    if (/^\[?\d{2}:\d{2}:\d{2}[.,]\d+/.test(line)) return true
    if (/^\[?(?:ERROR|FATAL|SEVERE|WARN|WARNING|INFO|DEBUG|TRACE)\]?[:\s\t]/i.test(line)) return true

    // 缩进多格通常为堆栈或格式化 JSON 延续行
    if (/^\s{2,}/.test(line)) return false

    // 没有上一块时开启首块
    if (!currentBlock) return true

    // 上一块有内容且当前行以常见延续符号开头
    if (/^[\s{\[\"\'\-\+\*]/.test(line)) return false

    return true
  }

  for (let i = 0; i < rawLines.length; i++) {
    const line = rawLines[i]
    if (!line && i === rawLines.length - 1) continue // 忽略尾部空行

    if (!currentBlock || isNewBlockStart(line)) {
      currentBlock = {
        id: blockIdCounter++,
        level: 'normal',
        rawLines: [line],
        rawText: line,
        hasStack: false
      }
      blocks.push(currentBlock)
    } else {
      currentBlock.rawLines.push(line)
      currentBlock.rawText += '\n' + line
      if (/^\s*(?:at\s+|Caused by:)/.test(line)) {
        currentBlock.hasStack = true
      }
    }
  }

  // 评估每个块的级别
  for (const b of blocks) {
    if (/\b(ERROR|FATAL|SEVERE|Exception|Error)\b/i.test(b.rawText)) {
      b.level = 'error'
    } else if (/\b(WARN|WARNING)\b/i.test(b.rawText)) {
      b.level = 'warn'
    } else if (/\b(INFO)\b/i.test(b.rawText)) {
      b.level = 'info'
    } else if (/\b(DEBUG)\b/i.test(b.rawText)) {
      b.level = 'debug'
    } else if (/\b(TRACE)\b/i.test(b.rawText)) {
      b.level = 'trace'
    }
  }

  return blocks
})

// 统计 ERROR / WARN / INFO 出现频次（以独立事件块为基准）
const stats = computed(() => {
  let err = 0
  let warn = 0
  let info = 0
  for (const b of parsedLogBlocks.value) {
    if (b.level === 'error') err++
    else if (b.level === 'warn') warn++
    else if (b.level === 'info') info++
  }
  return { err, warn, info }
})

// 过滤后的日志块列表（保留完整堆栈）
const filteredBlocks = computed(() => {
  const filter = levelFilter.value
  const kw = searchKeyword.value.trim().toLowerCase()

  return parsedLogBlocks.value.filter(block => {
    if (filter === 'error' && block.level !== 'error') return false
    if (filter === 'warn' && block.level !== 'warn') return false
    if (filter === 'info' && block.level !== 'info') return false
    if (kw && !block.rawText.toLowerCase().includes(kw)) return false
    return true
  })
})

function escapeHtml(str: string): string {
  return str
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#039;')
}

// 核心色彩语法着色渲染
function renderLineHtml(raw: string): string {
  let line = escapeHtml(raw)
  const kw = searchKeyword.value.trim()
  if (kw) {
    const kwRegex = new RegExp(`(${kw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')})`, 'gi')
    line = line.replace(kwRegex, '<mark class="log-mark">$1</mark>')
  }

  // 堆栈行着色
  if (/^\s*(?:at\s+|Caused by:|\.{3}\s+\d+\s+more)/.test(raw)) {
    return `<span class="stack-text">${line}</span>`
  }

  // 级别高亮着色芯片
  line = line.replace(/\b(ERROR|FATAL|SEVERE)\b/g, '<span class="lvl-error">$1</span>')
  line = line.replace(/\b(WARN|WARNING)\b/g, '<span class="lvl-warn">$1</span>')
  line = line.replace(/\b(INFO)\b/g, '<span class="lvl-info">$1</span>')
  line = line.replace(/\b(DEBUG)\b/g, '<span class="lvl-debug">$1</span>')
  line = line.replace(/\b(TRACE)\b/g, '<span class="lvl-trace">$1</span>')

  // 时间戳微暗淡化
  line = line.replace(/\b(\d{4}-\d{2}-\d{2}[T\s]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)\b/g, '<span class="log-time">$1</span>')

  return line
}

function getRowClass(line: string): string {
  const isStack = /^\s*(?:at\s+|Caused by:|\.{3}\s+\d+\s+more)/.test(line)
  if (isStack) return 'log-row-stack'
  if (/\b(ERROR|FATAL|SEVERE|Exception)\b/i.test(line)) return 'line-error'
  if (/\b(WARN|WARNING)\b/i.test(line)) return 'line-warn'
  return ''
}

// 点击块聚焦高亮
const selectBlock = (id: number) => {
  if (selectedBlockId.value === id) {
    selectedBlockId.value = null
  } else {
    selectedBlockId.value = id
    // 用户聚焦某个块时，临时暂停自动滚屏以免干扰阅读
    if (autoScroll.value) {
      autoScroll.value = false
    }
  }
}

// 复制单个代码块
const copyBlock = (block: LogBlock) => {
  if (!block.rawText) return
  navigator.clipboard.writeText(block.rawText)
  ElMessage.success(`已复制该段日志代码块（共 ${block.rawLines.length} 行）`)
}

const scrollToBottom = () => {
  if (autoScroll.value && logContainer.value) {
    logContainer.value.scrollTop = logContainer.value.scrollHeight
  }
}

const handleScroll = () => {
  if (!logContainer.value) return
  const { scrollTop, scrollHeight, clientHeight } = logContainer.value
  // 如果用户往上滚动超过 50px，自动暂停滚屏以方便阅读历史
  const isNearBottom = scrollHeight - scrollTop - clientHeight < 50
  if (!isNearBottom && autoScroll.value) {
    autoScroll.value = false
  } else if (isNearBottom && !autoScroll.value) {
    autoScroll.value = true
  }
}

const toggleAutoScroll = () => {
  autoScroll.value = !autoScroll.value
  if (autoScroll.value) {
    scrollToBottom()
  }
}

const clearLogs = () => {
  logs.value = ''
  selectedBlockId.value = null
  ElMessage.info('已清空当前视窗日志')
}

const copyLogs = () => {
  const content = filteredBlocks.value.map(b => b.rawText).join('\n')
  if (!content) return
  navigator.clipboard.writeText(content)
  ElMessage.success('已复制全部日志到剪贴板')
}

// 建立 WebSocket 实时流式长连接
const connectWebSocket = () => {
  if (!props.serverId) return
  if (props.logMode === 'docker' && !props.containerId) return
  if (props.logMode === 'host' && !currentHostLogPath.value) return
  closeWebSocket()

  connecting.value = true
  let wsUrl = ''
  if (props.logMode === 'host') {
    wsUrl = getHostLogsWsUrl(props.serverId, currentHostLogPath.value, tailLines.value)
  } else {
    const bridgeUrl = getBridgeBaseUrl()
    let baseWs = ''
    if (bridgeUrl) {
      baseWs = bridgeUrl.replace(/^http/, 'ws')
    } else {
      const loc = window.location
      baseWs = (loc.protocol === 'https:' ? 'wss://' : 'ws://') + loc.host
    }
    wsUrl = `${baseWs}/api/servers/${props.serverId}/docker/containers/${props.containerId}/logs/ws?tail=${tailLines.value}`
  }

  try {
    ws = new WebSocket(wsUrl)
  } catch (err: any) {
    connecting.value = false
    connectionStatus.value = 'disconnected'
    ElMessage.error(`建立日志连接失败: ${err.message}`)
    return
  }

  ws.onopen = () => {
    connecting.value = false
    connectionStatus.value = 'connected'
    lastLogTime = Date.now()
    remainingIdleSeconds.value = idleTimeout.value
    startIdleCheck()
  }

  ws.onmessage = (event) => {
    if (typeof event.data === 'string') {
      logs.value += event.data
      if (logs.value.length > MAX_LOG_LENGTH) {
        logs.value = logs.value.slice(logs.value.length - MAX_LOG_LENGTH)
      }
      lastLogTime = Date.now()
      remainingIdleSeconds.value = idleTimeout.value
      nextTick(scrollToBottom)
    }
  }

  ws.onerror = (err) => {
    console.error('WebSocket 日志通道异常', err)
    connecting.value = false
  }

  ws.onclose = () => {
    connecting.value = false
    if (connectionStatus.value === 'connected') {
      connectionStatus.value = 'disconnected'
    }
    stopIdleCheck()
  }
}

// 安全关闭长连接（触发 Go 后端立即杀掉远端 docker logs 进程）
const closeWebSocket = () => {
  if (ws) {
    ws.onclose = null
    ws.onerror = null
    ws.close()
    ws = null
  }
  stopIdleCheck()
}

const disconnectManually = () => {
  connectionStatus.value = 'idle'
  closeWebSocket()
  ElMessage.info('已主动挂起长连接，服务器端追踪进程已关闭')
}

// 静默休眠计时检查器
const startIdleCheck = () => {
  stopIdleCheck()
  idleTicker = setInterval(() => {
    if (idleTimeout.value <= 0 || connectionStatus.value !== 'connected') return
    const elapsedSeconds = Math.floor((Date.now() - lastLogTime) / 1000)
    const remain = idleTimeout.value - elapsedSeconds
    if (remain <= 0) {
      remainingIdleSeconds.value = 0
      connectionStatus.value = 'idle'
      closeWebSocket()
      ElMessage.warning(`超过 ${idleTimeout.value} 秒无新日志，已自动挂起连接以保护服务器资源`)
    } else {
      remainingIdleSeconds.value = remain
    }
  }, 1000)
}

const stopIdleCheck = () => {
  if (idleTicker) {
    clearInterval(idleTicker)
    idleTicker = null
  }
}

const resetIdleTimer = () => {
  lastLogTime = Date.now()
  remainingIdleSeconds.value = idleTimeout.value
}

const handleTailChange = () => {
  logs.value = ''
  selectedBlockId.value = null
  connectWebSocket()
}

watch(() => props.modelValue, (isOpen) => {
  if (isOpen) {
    logs.value = ''
    selectedBlockId.value = null
    autoScroll.value = true
    if (props.logMode === 'host') {
      fetchHostLogFiles()
    } else {
      connectWebSocket()
    }
  } else {
    // 关键：弹窗一旦关闭，立即 100% 斩断 WebSocket 连接，后端杀死远端追踪进程
    closeWebSocket()
    connectionStatus.value = 'disconnected'
  }
})

onBeforeUnmount(() => {
  closeWebSocket()
})
</script>

<style>
/* ========================================================
   全局精准控制 logs-dialog 弹窗容器（因为 el-dialog 默认 teleport 挂载到 body 下）
   ======================================================== */
.el-overlay:has(.logs-dialog) {
  overflow: hidden !important; /* 彻底禁止页面级外部滚动条，杜绝弹窗被滚出屏幕 */
}

.el-overlay:has(.logs-dialog) .el-overlay-dialog {
  overflow: hidden !important;
  display: flex !important;
  flex-direction: column !important;
  align-items: center !important;
  justify-content: flex-start !important;
  padding-top: 3vh !important;
  padding-bottom: 2vh !important;
  box-sizing: border-box !important;
}

/* 弹窗白底卡片本体：严密包裹，禁止任何溢出 */
.el-dialog.logs-dialog {
  position: relative !important;
  display: flex !important;
  flex-direction: column !important;
  margin: 0 !important;
  overflow: hidden !important; /* 核心：彻底截断内部子元素一切向外溢出 */
  border-radius: 12px !important;
  box-shadow: 0 25px 60px -15px rgba(0, 0, 0, 0.45) !important;
  transition: none !important;
  background: #ffffff !important;
  box-sizing: border-box !important;
}

.el-dialog.logs-dialog .el-dialog__header {
  margin-right: 0 !important;
  padding: 12px 18px 8px 18px !important;
  flex-shrink: 0 !important;
  border-bottom: 1px solid #f1f5f9 !important;
}

.el-dialog.logs-dialog .el-dialog__body {
  padding: 8px 16px 14px 16px !important;
  overflow: hidden !important;
  box-sizing: border-box !important;
}
</style>

<style scoped>
/* 自定义可拖拽头部 */
.dialog-header-custom {
  display: flex;
  justify-content: space-between;
  align-items: center;
  user-select: none;
  cursor: move;
  padding-right: 28px;
}

.header-title-box {
  display: flex;
  align-items: center;
  gap: 8px;
}

.header-icon {
  font-size: 16px;
}

.header-title-text {
  font-weight: 700;
  font-size: 15px;
  color: #0f172a;
}

.drag-hint {
  font-size: 11px;
  color: #94a3b8;
  background: #f1f5f9;
  padding: 1px 6px;
  border-radius: 8px;
  font-weight: 500;
}

.size-hint {
  font-size: 11px;
  color: #64748b;
  background: rgba(15, 23, 42, 0.05);
  padding: 1px 7px;
  border-radius: 8px;
  font-family: monospace;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.header-tool-btn {
  border-radius: 14px;
  height: 26px;
  font-size: 12px;
  padding: 0 10px;
}

/* 顶部控制栏：固定高度 */
.logs-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
  flex-wrap: wrap;
  gap: 8px;
}

.toolbar-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.toolbar-right {
  display: flex;
  align-items: center;
  gap: 6px;
}

.selected-status-pill {
  font-size: 11px;
  background: rgba(56, 189, 248, 0.15);
  color: #0284c7;
  border: 1px solid rgba(56, 189, 248, 0.35);
  padding: 2px 8px;
  border-radius: 12px;
  display: flex;
  align-items: center;
  gap: 4px;
  font-weight: 600;
}

.clear-select-btn {
  background: none;
  border: none;
  color: #0284c7;
  cursor: pointer;
  padding: 0 2px;
  font-size: 11px;
  font-weight: 700;
}

.clear-select-btn:hover {
  color: #ef4444;
}

/* 日志级别筛选芯片 */
.level-chips {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-left: 6px;
}

.lvl-chip {
  font-size: 11px;
  font-weight: 600;
  padding: 3px 8px;
  border-radius: 12px;
  cursor: pointer;
  background: rgba(0, 0, 0, 0.04);
  color: #64748b;
  border: 1px solid rgba(0, 0, 0, 0.06);
  transition: all 0.15s ease;
  user-select: none;
}

.lvl-chip:hover {
  background: rgba(0, 0, 0, 0.08);
}

.lvl-chip.active {
  background: #1e293b;
  color: #ffffff;
  border-color: #1e293b;
}

.chip-error.active {
  background: #ef4444 !important;
  color: #ffffff !important;
  border-color: #ef4444 !important;
}

.chip-warn.active {
  background: #f59e0b !important;
  color: #ffffff !important;
  border-color: #f59e0b !important;
}

.chip-info.active {
  background: #0284c7 !important;
  color: #ffffff !important;
  border-color: #0284c7 !important;
}

.count-badge {
  font-size: 10px;
  opacity: 0.85;
}

/* 实时状态提示横幅 */
.stream-status-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 12px;
  border-radius: 8px;
  margin-bottom: 8px;
  font-size: 12px;
}

.stream-status-bar.connected {
  background: rgba(16, 185, 129, 0.08);
  border: 1px solid rgba(16, 185, 129, 0.25);
  color: #065f46;
}

.stream-status-bar.idle {
  background: rgba(245, 158, 11, 0.08);
  border: 1px solid rgba(245, 158, 11, 0.25);
  color: #92400e;
}

.stream-status-bar.disconnected {
  background: rgba(148, 163, 184, 0.1);
  border: 1px solid rgba(148, 163, 184, 0.2);
  color: #475569;
}

.status-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.live-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #10b981;
}

.pulse {
  box-shadow: 0 0 0 0 rgba(16, 185, 129, 0.7);
  animation: pulse-green 1.8s infinite;
}

@keyframes pulse-green {
  0% {
    transform: scale(0.95);
    box-shadow: 0 0 0 0 rgba(16, 185, 129, 0.7);
  }
  70% {
    transform: scale(1);
    box-shadow: 0 0 0 6px rgba(16, 185, 129, 0);
  }
  100% {
    transform: scale(0.95);
    box-shadow: 0 0 0 0 rgba(16, 185, 129, 0);
  }
}

.idle-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #f59e0b;
}

.offline-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #94a3b8;
}

.status-text {
  font-weight: 600;
}

.idle-hint {
  font-weight: 400;
  opacity: 0.85;
}

.reconnect-btn {
  font-weight: 500;
}

/* 终端输出视窗：严格受限高度，100% 严禁溢出顶出弹窗底框 */
.log-viewer {
  display: block;
  box-sizing: border-box;
  background: #0b1120;
  border-radius: 8px;
  overflow-y: auto !important;
  overflow-x: hidden !important;
  padding: 12px 14px;
  border: 1px solid #1e293b;
  box-shadow: inset 0 2px 10px rgba(0, 0, 0, 0.5);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
  font-size: 12.5px;
  transition: height 0.05s linear;
}

.loading-box {
  color: #64748b;
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  gap: 8px;
  font-size: 13px;
}

.empty-log-hint {
  color: #64748b;
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  font-size: 13px;
}

.log-content-blocks {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

/* 结构化日志块 */
.log-block {
  position: relative;
  padding: 4px 8px;
  border-radius: 6px;
  background: rgba(15, 23, 42, 0.35);
  border: 1px solid rgba(255, 255, 255, 0.03);
  border-left: 3px solid #334155;
  cursor: pointer;
  transition: background 0.15s ease, border-color 0.15s ease;
  white-space: pre-wrap;
  word-break: break-all;
}

.log-block:hover {
  background: rgba(30, 41, 59, 0.55);
  border-color: rgba(56, 189, 248, 0.2);
  border-left-color: #38bdf8;
}

.log-block.block-error {
  border-left-color: #ef4444;
}

.log-block.block-warn {
  border-left-color: #f59e0b;
}

.log-block.block-info {
  border-left-color: #0284c7;
}

/* 选中高亮的发光代码块样式 */
.log-block.is-selected {
  background: #0f172a !important;
  border: 1px solid #38bdf8 !important;
  border-left: 4px solid #38bdf8 !important;
  box-shadow: 0 0 20px rgba(56, 189, 248, 0.25), inset 0 0 10px rgba(56, 189, 248, 0.06);
  padding-top: 34px !important;
  margin: 6px 0;
}

.log-block.block-error.is-selected {
  border: 1px solid #ef4444 !important;
  border-left: 4px solid #ef4444 !important;
  box-shadow: 0 0 22px rgba(239, 68, 68, 0.3), inset 0 0 10px rgba(239, 68, 68, 0.06);
}

.log-block.block-warn.is-selected {
  border: 1px solid #f59e0b !important;
  border-left: 4px solid #f59e0b !important;
  box-shadow: 0 0 20px rgba(245, 158, 11, 0.28), inset 0 0 10px rgba(245, 158, 11, 0.06);
}

/* 选定块顶部的浮动控制条 */
.block-floating-bar {
  position: absolute;
  top: 3px;
  left: 6px;
  right: 6px;
  height: 28px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  background: rgba(15, 23, 42, 0.95);
  backdrop-filter: blur(8px);
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  padding: 0 6px;
  border-radius: 4px;
  z-index: 10;
}

.block-bar-left {
  display: flex;
  align-items: center;
  gap: 6px;
}

.block-tag-badge {
  font-size: 11px;
  font-family: monospace;
  color: #38bdf8;
  background: rgba(56, 189, 248, 0.15);
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 700;
}

.block-lines-badge {
  font-size: 11px;
  color: #94a3b8;
}

.block-badge-err {
  font-size: 10.5px;
  color: #ef4444;
  background: rgba(239, 68, 68, 0.15);
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 600;
}

.block-badge-warn {
  font-size: 10.5px;
  color: #f59e0b;
  background: rgba(245, 158, 11, 0.15);
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 600;
}

.block-badge-info {
  font-size: 10.5px;
  color: #38bdf8;
  background: rgba(56, 189, 248, 0.12);
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 600;
}

.block-bar-right {
  display: flex;
  align-items: center;
  gap: 6px;
}

.block-copy-btn {
  background: #0284c7;
  color: #ffffff;
  border: none;
  border-radius: 4px;
  padding: 3px 8px;
  font-size: 11px;
  cursor: pointer;
  font-weight: 600;
  transition: background 0.15s ease;
  display: flex;
  align-items: center;
  gap: 3px;
}

.block-copy-btn:hover {
  background: #0369a1;
}

.block-close-btn {
  background: transparent;
  color: #94a3b8;
  border: none;
  border-radius: 4px;
  padding: 2px 6px;
  font-size: 11px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.block-close-btn:hover {
  color: #ef4444;
  background: rgba(239, 68, 68, 0.1);
}

/* 具体日志行内部样式 */
.log-row {
  line-height: 1.6;
  color: #e2e8f0;
}

.line-error {
  color: #fca5a5;
}

.line-warn {
  color: #fde047;
}

:deep(.log-row-stack) {
  line-height: 1.5;
}

:deep(.stack-text) {
  color: #fca5a5;
  padding-left: 18px;
  display: inline-block;
  opacity: 0.92;
  font-size: 11.8px;
}

:deep(.lvl-error) {
  color: #ef4444;
  font-weight: 700;
  background: rgba(239, 68, 68, 0.18);
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid rgba(239, 68, 68, 0.35);
  margin: 0 2px;
}

:deep(.lvl-warn) {
  color: #f59e0b;
  font-weight: 700;
  background: rgba(245, 158, 11, 0.18);
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid rgba(245, 158, 11, 0.35);
  margin: 0 2px;
}

:deep(.lvl-info) {
  color: #38bdf8;
  font-weight: 600;
  background: rgba(56, 189, 248, 0.12);
  padding: 1px 5px;
  border-radius: 4px;
  margin: 0 2px;
}

:deep(.lvl-debug) {
  color: #c084fc;
  font-weight: 500;
}

:deep(.lvl-trace) {
  color: #94a3b8;
}

:deep(.log-time) {
  color: #64748b;
  font-size: 11.5px;
}

:deep(.log-mark) {
  background: #fef08a;
  color: #0f172a;
  font-weight: 700;
  border-radius: 2px;
  padding: 0 3px;
}

/* 全向边框拉伸手柄 */
.resize-edge {
  position: absolute;
  z-index: 50;
  background: transparent;
  transition: background 0.15s ease;
}

.resize-edge-right {
  top: 0;
  right: 0;
  width: 8px;
  height: 100%;
  cursor: ew-resize;
}

.resize-edge-right:hover {
  background: rgba(56, 189, 248, 0.22);
  box-shadow: -1px 0 6px rgba(56, 189, 248, 0.4);
}

.resize-edge-bottom {
  bottom: 0;
  left: 0;
  width: 100%;
  height: 8px;
  cursor: ns-resize;
}

.resize-edge-bottom:hover {
  background: rgba(56, 189, 248, 0.22);
  box-shadow: 0 -1px 6px rgba(56, 189, 248, 0.4);
}

/* 右下角对角手柄 */
.resize-corner-br {
  position: absolute;
  right: 0;
  bottom: 0;
  width: 24px;
  height: 24px;
  cursor: nwse-resize;
  z-index: 55;
  display: flex;
  align-items: flex-end;
  justify-content: flex-end;
  padding: 4px;
  color: #94a3b8;
  user-select: none;
  transition: color 0.15s ease, transform 0.15s ease;
}

.resize-corner-br:hover {
  color: #38bdf8;
  transform: scale(1.15);
}

/* 拖拽全局透明遮罩 */
.resizing-global-overlay {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  z-index: 99999;
  background: transparent;
  user-select: none;
}

/* 拖拽中的尺寸气泡 */
.resize-indicator-toast {
  position: absolute;
  right: 32px;
  bottom: 8px;
  background: rgba(15, 23, 42, 0.92);
  color: #38bdf8;
  border: 1px solid rgba(56, 189, 248, 0.4);
  padding: 2px 8px;
  border-radius: 12px;
  font-size: 11px;
  font-family: monospace;
  pointer-events: none;
  z-index: 60;
  box-shadow: 0 2px 10px rgba(0, 0, 0, 0.4);
}
</style>
