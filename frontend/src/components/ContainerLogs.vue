<template>
  <el-dialog
    v-model="dialogVisible"
    :width="isFullscreen ? '98vw' : `${dialogWidth}px`"
    :fullscreen="isFullscreen"
    top="3vh"
    draggable
    class="logs-dialog"
    :style="isFullscreen ? {} : { height: `${dialogHeight}px` }"
    destroy-on-close
    @close="handleDialogClose"
  >
    <!-- 自定义可拖拽头部与全屏按钮 -->
    <template #header>
      <div class="dialog-header-custom">
        <div class="header-title-box">
          <span class="header-icon">{{ logMode === 'host' ? '🖥️' : '📑' }}</span>
          <span class="header-title-text">
            {{
              logMode === 'host'
                ? `宿主机实时日志: ${serviceName || serviceType} (${currentHostLogName || '日志追踪'})`
                : `容器日志与宿主机追踪: ${containerName || containerId}`
            }}
          </span>
          <span class="drag-hint" title="可按住头部在屏幕任意拖动">✥ 可拖拽</span>
          <span v-if="!isFullscreen" class="size-hint" title="边框与右下角均可拉伸缩放">
            ⤡ {{ dialogWidth }} × {{ dialogHeight }}px
          </span>
        </div>
        <div class="header-actions">
          <el-button
            v-if="logMode === 'docker'"
            size="small"
            class="header-tool-btn"
            :type="showHostFilesPanel ? 'primary' : 'default'"
            plain
            :loading="hostLogsLoading"
            @click="showHostFilesPanel = !showHostFilesPanel"
          >
            📂 宿主机文件 ({{ hostReport?.files.length || 0 }})
          </el-button>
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

    <!-- Docker 模式：宿主机真实日志文件定位与写入诊断条 -->
    <div v-if="logMode === 'docker'" class="host-locator-wrap">
      <div class="host-locator-bar" :class="`diag-${hostReport?.diagnosis?.level || 'info'}`">
        <div class="locator-left">
          <span class="diag-badge" :class="`badge-${hostReport?.diagnosis?.level || 'info'}`">
            {{
              hostLogsLoading
                ? '探测中...'
                : hostReport?.diagnosis?.level === 'healthy'
                  ? '● 写入正常'
                  : hostReport?.diagnosis?.level === 'warn'
                    ? '⚠ 路径诊断'
                    : 'ℹ 日志定位'
            }}
          </span>
          <span
            class="diag-title"
            :title="hostReport?.diagnosis?.detail || '正在扫描容器挂载卷、Docker LogPath 与进程实际写入文件'"
          >
            {{ hostLogsLoading ? '正在反查容器挂载目录与宿主机真实日志文件...' : (hostReport?.diagnosis?.title || '已就绪') }}
          </span>
        </div>

        <div class="locator-right">
          <el-select
            v-model="activeDockerSource"
            size="small"
            style="width: 248px;"
            :disabled="hostLogsLoading"
            @change="handleDockerSourceChange"
          >
            <el-option label="📺 容器标准输出 (docker logs)" value="stdout" />
            <el-option
              v-for="item in dockerSelectableFiles"
              :key="item.id"
              :label="formatFileOptionLabel(item)"
              :value="item.id"
            />
          </el-select>

          <el-button
            v-if="primaryDirectHostFile"
            size="small"
            type="success"
            plain
            :loading="downloading"
            :title="`直接下载当前容器真实日志文件 (${primaryDirectHostFile.hostPath ? settingsStore.maskPath(primaryDirectHostFile.hostPath) : primaryDirectHostFile.containerPath})`"
            @click="handleDownloadSingleFile(primaryDirectHostFile)"
          >
            ⬇ 下载 {{ primaryDirectHostFile.name }} ({{ primaryDirectHostFile.sizeHuman }})
          </el-button>

          <el-button
            v-if="primaryHostLocation"
            size="small"
            plain
            :title="primaryHostLocation.highlightPath ? '跳转到服务器文件管理对应目录并高亮定位该日志文件' : '跳转到服务器文件管理对应宿主机目录'"
            @click="jumpToHostTarget(primaryHostLocation)"
          >
            {{ primaryHostLocation.highlightPath ? '定位文件' : '前往宿主机目录' }}
          </el-button>

          <el-button
            size="small"
            plain
            :loading="hostLogsLoading"
            title="重新探测宿主机挂载与进程打开的日志文件"
            @click="fetchDockerHostLogs"
          >
            重测
          </el-button>
        </div>
      </div>

      <div v-if="hostReport?.diagnosis?.detail && showHostFilesPanel" class="diag-detail-box">
        {{ hostReport.diagnosis.detail }}
      </div>

      <!-- 展开的宿主机关联日志文件列表（支持直下/批量打包/切换追踪） -->
      <div v-if="showHostFilesPanel" class="host-files-drawer">
        <div class="host-files-header">
          <div class="hf-header-left">
            <span class="hf-title">宿主机及容器关联日志文件</span>
            <span v-if="hostReport?.mounts?.length" class="hf-mount-summary">
              挂载目录：
              <template v-for="(m, idx) in hostReport.mounts.slice(0, 3)" :key="m.source + idx">
                <button type="button" class="mount-jump-link mono-val" @click="jumpToHostDir(m.source)">
                  {{ settingsStore.maskPath(m.source) }} ({{ m.logCount }}个)
                </button>
              </template>
            </span>
          </div>
          <div class="hf-header-right">
            <el-button
              v-if="selectedHostFiles.length > 0"
              size="small"
              type="primary"
              plain
              :loading="downloading"
              @click="handleDownloadSelectedHostFiles"
            >
              {{ selectedFilesActionLabel }} ({{ selectedHostFiles.length }})
            </el-button>
            <el-button size="small" link @click="showHostFilesPanel = false">收起 ▲</el-button>
          </div>
        </div>

        <el-table
          ref="hostFilesTableRef"
          :data="hostReport?.files || []"
          size="small"
          max-height="180"
          stripe
          empty-text="未探测到宿主机挂载或容器内日志文件，可直接使用下方标准输出导出"
          @selection-change="handleHostFileSelectionChange"
        >
          <el-table-column type="selection" width="38" />
          <el-table-column label="日志文件" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">
              <div class="hf-name-cell">
                <span class="hf-name mono-val">{{ row.name }}</span>
                <span v-if="row.openedByProcess" class="tag-active">正在写入</span>
                <span v-else-if="row.isToday" class="tag-today">今日</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="来源与真实路径" min-width="260" show-overflow-tooltip>
            <template #default="{ row }">
              <div class="hf-path-cell">
                <span class="src-pill" :class="`src-${row.sourceType}`">
                  {{ formatSourceLabel(row.sourceType) }}
                </span>
                <span class="mono-val hf-path">{{ row.hostPath ? settingsStore.maskPath(row.hostPath) : row.containerPath }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column prop="sizeHuman" label="大小" width="96" />
          <el-table-column prop="modTimeStr" label="修改时间" width="160" />
          <el-table-column label="操作" width="186" fixed="right" align="right">
            <template #default="{ row }">
              <div class="hf-row-actions">
                <el-button
                  size="small"
                  link
                  type="primary"
                  @click="switchToDockerFile(row)"
                >
                  {{ row.isCompressed ? '预览' : '追踪' }}
                </el-button>
                <el-button
                  size="small"
                  link
                  type="success"
                  :loading="downloading"
                  @click="handleDownloadSingleFile(row)"
                >
                  下载
                </el-button>
                <el-button
                  v-if="row.hostPath && (row.sourceType === 'host_mount' || row.sourceType === 'docker_json')"
                  size="small"
                  link
                  @click="jumpToHostTarget({ dirPath: getParentDir(row.hostPath), highlightPath: row.hostPath })"
                >
                  定位
                </el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <!-- 顶部极客控制栏 -->
    <div class="logs-toolbar">
      <div class="toolbar-left">
        <!-- 宿主机日志文件下拉切换 (host 模式) -->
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
          <button class="clear-select-btn" @click="clearSelectedBlock">✕ 取消</button>
        </span>
        <el-button
          size="small"
          :type="isPaused ? 'primary' : 'warning'"
          :plain="!isPaused"
          :disabled="(connectionStatus !== 'connected' && !isPaused) || Boolean(activeSelectedDockerFile?.isCompressed)"
          :title="isPaused ? '点击或按空格键继续接收新日志并跳至底部' : '点击或按空格键冻结当前画面（后台暂存新日志，不顶走当前内容）'"
          @click="togglePause"
        >
          <template v-if="isPaused">
            ▶ 继续追踪
            <span v-if="pausedLineCount > 0" class="btn-paused-count">(+{{ pausedLineCount }})</span>
          </template>
          <template v-else>
            ⏸ 暂停日志
          </template>
        </el-button>
        <el-button size="small" @click="clearLogs">清屏</el-button>
        <el-button size="small" type="primary" plain @click="copyLogs">全部复制</el-button>
        <el-dropdown trigger="click" @command="handleDownloadCommand">
          <el-button size="small" type="success" plain :loading="downloading">
            ⬇ 下载日志 ▾
          </el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <template v-if="logMode === 'docker' && activeSelectedDockerFile">
                <el-dropdown-item command="file_full">
                  下载完整当前文件 ({{ activeSelectedDockerFile.sizeHuman }})
                </el-dropdown-item>
                <el-dropdown-item v-if="!activeSelectedDockerFile.isCompressed" command="file_gzip">
                  压缩下载完整文件 (.gz)
                </el-dropdown-item>
                <el-dropdown-item v-if="!activeSelectedDockerFile.isCompressed" command="file_tail_10000">
                  仅下载末尾 10000 行 (.log)
                </el-dropdown-item>
                <el-dropdown-item command="view_snapshot" divided>
                  导出当前视窗筛选日志 (.log)
                </el-dropdown-item>
              </template>
              <template v-else-if="logMode === 'docker'">
                <el-dropdown-item v-if="primaryDirectHostFile" command="primary_direct_file">
                  ⬇ 下载直接日志 ({{ primaryDirectHostFile.name }} · {{ primaryDirectHostFile.sizeHuman }})
                </el-dropdown-item>
                <el-dropdown-item command="stdout_full" :divided="Boolean(primaryDirectHostFile)">
                  下载完整标准输出日志 (.log)
                </el-dropdown-item>
                <el-dropdown-item command="stdout_gzip">
                  压缩下载全部标准输出 (.log.gz)
                </el-dropdown-item>
                <el-dropdown-item command="stdout_today">
                  下载今天全部标准输出 (.log)
                </el-dropdown-item>
                <el-dropdown-item command="stdout_1h">
                  下载最近 1 小时日志 (.log)
                </el-dropdown-item>
                <el-dropdown-item command="stdout_tail_5000">
                  下载最新 5000 行日志 (.log)
                </el-dropdown-item>
                <el-dropdown-item command="view_snapshot" divided>
                  导出当前视窗筛选日志 (.log)
                </el-dropdown-item>
              </template>
              <template v-else>
                <el-dropdown-item v-if="currentHostLogPath" command="host_file_full">
                  下载完整宿主机日志文件
                </el-dropdown-item>
                <el-dropdown-item command="view_snapshot">
                  导出当前视窗筛选日志 (.log)
                </el-dropdown-item>
              </template>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>
    </div>

    <!-- 实时状态与服务器资源保护横幅 -->
    <div
      class="stream-status-bar"
      :class="connectionStatus === 'connected' && isPaused ? 'paused' : connectionStatus"
    >
      <template v-if="connectionStatus === 'connected' && isPaused">
        <div class="status-left">
          <span class="paused-dot"></span>
          <span class="status-text">
            {{
              pauseReason === 'scroll'
                ? '浏览历史中，已自动暂停'
                : pauseReason === 'select'
                  ? '聚焦排查中，已自动暂停'
                  : '已手动暂停画面'
            }}
          </span>
          <span class="idle-hint">
            <template v-if="pausedLineCount > 0">
              · 后台已暂存 +{{ pausedLineCount }} 行新日志（当前画面完全冻结，不会覆盖或裁剪{{ pausedBufferTrimmed ? '；暂存已达上限仅保留最新片段' : '' }}）
            </template>
            <template v-else>
              · 当前画面已完全冻结，新日志将进入后台暂存（按空格键恢复）
            </template>
          </span>
        </div>
        <div class="status-actions">
          <el-button size="small" type="primary" @click="resumeLogs({ jumpToBottom: true })">
            ▶ 继续追踪<span v-if="pausedLineCount > 0"> (+{{ pausedLineCount }})</span>
          </el-button>
          <el-button size="small" link type="warning" @click="disconnectManually">
            挂起断开
          </el-button>
        </div>
      </template>

      <template v-else-if="connectionStatus === 'connected'">
        <div class="status-left">
          <span class="live-dot pulse"></span>
          <span class="status-text">{{ streamStatusLabel }}</span>
          <span v-if="idleTimeout > 0" class="idle-hint">
            · 若连续 {{ remainingIdleSeconds }}s 无新日志将自动挂起断开以释放服务器资源
          </span>
        </div>
        <div class="status-actions">
          <el-button
            v-if="!activeSelectedDockerFile?.isCompressed"
            size="small"
            link
            type="warning"
            @click="pauseLogs('manual')"
          >
            ⏸ 暂停画面
          </el-button>
          <el-button size="small" link type="warning" @click="disconnectManually">
            挂起断开
          </el-button>
        </div>
      </template>

      <template v-else-if="connectionStatus === 'idle'">
        <div class="status-left">
          <span class="idle-dot"></span>
          <span class="status-text">已自动挂起断开（远端追踪进程已关闭，服务器资源 0 占用）</span>
        </div>
        <div class="status-actions">
          <el-button v-if="pausedLineCount > 0" size="small" plain @click="flushPausedOnly">
            查看暂存 (+{{ pausedLineCount }})
          </el-button>
          <el-button size="small" type="primary" class="reconnect-btn" :loading="connecting" @click="connectWebSocket">
            ⚡️ 立即重新连接
          </el-button>
        </div>
      </template>

      <template v-else>
        <div class="status-left">
          <span class="offline-dot"></span>
          <span class="status-text">{{ activeSelectedDockerFile?.isCompressed ? '归档预览已加载完成' : '连接已断开' }}</span>
        </div>
        <div class="status-actions">
          <el-button v-if="pausedLineCount > 0" size="small" plain @click="flushPausedOnly">
            查看暂存 (+{{ pausedLineCount }})
          </el-button>
          <el-button size="small" type="primary" class="reconnect-btn" :loading="connecting" @click="connectWebSocket">
            重新连接
          </el-button>
        </div>
      </template>
    </div>

    <!-- 终端日志输出视窗 (flex 自适应容器剩余高度，100% 严禁溢出弹窗) -->
    <div class="log-viewer-wrapper">
      <div
        ref="logContainer"
        class="log-viewer"
        @scroll="handleScroll"
        @wheel.passive="handleWheel"
        @mousedown="handleLogMouseDown"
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
                <button class="block-close-btn" title="取消锁定高亮" @click="clearSelectedBlock">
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

      <!-- 暂停期间底部悬浮恢复胶囊 -->
      <transition name="paused-pill-fade">
        <button
          v-if="isPaused && connectionStatus === 'connected'"
          type="button"
          class="paused-floating-pill"
          @click="resumeLogs({ jumpToBottom: true })"
        >
          <span class="pill-dot"></span>
          <span>已暂停</span>
          <span v-if="pausedLineCount > 0" class="pill-count-badge">+{{ pausedLineCount }} 行新日志</span>
          <span class="pill-action-text">↓ 继续并跳至最新</span>
        </button>
      </transition>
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
import {
  getServiceLogsList,
  getHostLogsWsUrl,
  getContainerHostLogs,
  getContainerLogsWsUrl,
  getContainerHostLogWsUrl,
  type ServiceLogFile,
  type ContainerHostLogsReport,
  type ContainerLogFile
} from '../api'
import {
  downloadBatchServerFiles,
  downloadContainerAssociatedLog,
  downloadContainerStdoutLogs,
  downloadServerFile,
  downloadTextContent
} from '../utils/localDownload'
import { useSettingsStore } from '../store/settings'
import SearchHistoryInput from './SearchHistoryInput.vue'

const settingsStore = useSettingsStore()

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

export interface HostDirJumpTarget {
  dirPath: string
  highlightPath?: string
}

const emit = defineEmits<{
  'update:modelValue': [val: boolean]
  'open-host-dir': [target: HostDirJumpTarget]
}>()

const hostLogsLoading = ref(false)
const hostReport = ref<ContainerHostLogsReport | null>(null)
const activeDockerSource = ref<string>('stdout')
const showHostFilesPanel = ref(false)
const hostFilesTableRef = ref<any>(null)
const selectedHostFiles = ref<ContainerLogFile[]>([])
const downloading = ref(false)

const dockerSelectableFiles = computed(() => hostReport.value?.files || [])
const activeSelectedDockerFile = computed<ContainerLogFile | null>(() => {
  if (activeDockerSource.value === 'stdout' || !hostReport.value) return null
  return hostReport.value.files.find(f => f.id === activeDockerSource.value) || null
})

const primaryDirectHostFile = computed<ContainerLogFile | null>(() => {
  const files = hostReport.value?.files || []
  if (files.length === 0) return null
  return (
    files.find(f => f.sourceType === 'host_mount' && f.openedByProcess && Boolean(f.hostPath)) ||
    files.find(f => f.sourceType === 'host_mount' && Boolean(f.hostPath)) ||
    files.find(f => f.sourceType === 'container_internal' && f.openedByProcess) ||
    files.find(f => f.sourceType === 'docker_json' && Boolean(f.hostPath)) ||
    null
  )
})

const primaryHostLocation = computed<HostDirJumpTarget | null>(() => {
  if (!hostReport.value) return null
  // 若直接日志文件在宿主机上（host_mount 或 docker_json），直接跳到它所在子目录并高亮对应文件
  if (primaryDirectHostFile.value?.hostPath) {
    return {
      dirPath: getParentDir(primaryDirectHostFile.value.hostPath),
      highlightPath: primaryDirectHostFile.value.hostPath
    }
  }
  const logDir = hostReport.value.diagnosis?.mountedLogDirs?.[0]
  if (logDir) return { dirPath: logDir }
  const firstMount = hostReport.value.mounts.find(m => m.source.startsWith('/'))
  return firstMount?.source ? { dirPath: firstMount.source } : null
})

const streamStatusLabel = computed(() => {
  if (props.logMode === 'host') {
    return `宿主机实时追踪中 (tail -f ${currentHostLogName.value || ''})`
  }
  if (activeSelectedDockerFile.value) {
    const f = activeSelectedDockerFile.value
    if (f.sourceType === 'container_internal') {
      return `容器内部日志追踪中 (${f.containerPath})`
    }
    return `宿主机关联日志追踪中 (${f.hostPath ? settingsStore.maskPath(f.hostPath) : f.name})`
  }
  return '实时流式追踪中 (Docker Logs -f)'
})

const formatSourceLabel = (st: string) => {
  switch (st) {
    case 'host_mount':
      return '宿主机挂载'
    case 'container_internal':
      return '容器内部'
    case 'docker_json':
      return 'Docker引擎'
    default:
      return st
  }
}

const formatFileOptionLabel = (f: ContainerLogFile) => {
  const prefix = f.openedByProcess ? '● ' : ''
  const srcTag = formatSourceLabel(f.sourceType)
  return `${prefix}${f.name} [${srcTag} · ${f.sizeHuman}]`
}

const getParentDir = (fullPath: string) => {
  const clean = (fullPath || '').replace(/\/+$/, '')
  const idx = clean.lastIndexOf('/')
  if (idx <= 0) return '/'
  return clean.slice(0, idx)
}

let dialogSessionSeq = 0

const fetchDockerHostLogs = async () => {
  if (!props.serverId || !props.containerId || props.logMode !== 'docker') return
  const seq = dialogSessionSeq
  hostLogsLoading.value = true
  try {
    const res = await getContainerHostLogs(props.serverId, props.containerId)
    if (!props.modelValue || seq !== dialogSessionSeq) return
    hostReport.value = res.data || null
    selectedHostFiles.value = []
    if (hostReport.value?.diagnosis?.level === 'warn' && hostReport.value.files.length > 0) {
      showHostFilesPanel.value = true
    }
  } catch (err: any) {
    if (!props.modelValue || seq !== dialogSessionSeq) return
    ElMessage.warning(`探测宿主机关联日志失败: ${err.message}`)
  } finally {
    if (seq === dialogSessionSeq) {
      hostLogsLoading.value = false
    }
  }
}

const handleDockerSourceChange = () => {
  clearPausedBuffer()
  isPaused.value = false
  pauseReason.value = null
  logs.value = ''
  selectedBlockId.value = null
  autoScroll.value = true
  lastScrollTop = 0
  connectWebSocket()
}

const switchToDockerFile = (file: ContainerLogFile) => {
  activeDockerSource.value = file.id
  showHostFilesPanel.value = false
  handleDockerSourceChange()
}

const jumpToHostTarget = (target: HostDirJumpTarget) => {
  if (!target?.dirPath) return
  dialogVisible.value = false
  emit('open-host-dir', target)
}

const jumpToHostDir = (dirPath: string) => {
  if (!dirPath) return
  jumpToHostTarget({ dirPath })
}

const handleHostFileSelectionChange = (rows: ContainerLogFile[]) => {
  selectedHostFiles.value = rows || []
}

const selectedFilesActionLabel = computed(() => {
  if (selectedHostFiles.value.length <= 1) return '下载选中日志'
  const hostItems = selectedHostFiles.value.filter(f => f.sourceType === 'host_mount' && f.hostPath)
  if (hostItems.length === selectedHostFiles.value.length) {
    const dirs = new Set(hostItems.map(f => getParentDir(f.hostPath!)))
    if (dirs.size === 1) return '打包下载 (.zip)'
  }
  return '批量下载选中日志'
})

const handleDownloadSingleFile = async (file: ContainerLogFile) => {
  if (!props.serverId || !props.containerId) return
  downloading.value = true
  try {
    await downloadContainerAssociatedLog(
      props.serverId,
      props.containerId,
      props.containerName || props.containerId,
      file
    )
  } catch (err: any) {
    ElMessage.error(`下载失败: ${err.message}`)
  } finally {
    downloading.value = false
  }
}

const handleDownloadSelectedHostFiles = async () => {
  if (selectedHostFiles.value.length === 0) return
  if (selectedHostFiles.value.length === 1) {
    await handleDownloadSingleFile(selectedHostFiles.value[0])
    return
  }

  downloading.value = true
  try {
    const hostItems = selectedHostFiles.value.filter(f => f.sourceType === 'host_mount' && f.hostPath)
    if (hostItems.length === selectedHostFiles.value.length) {
      const dirs = new Set(hostItems.map(f => getParentDir(f.hostPath!)))
      if (dirs.size === 1) {
        const baseDir = Array.from(dirs)[0]
        const names = hostItems.map(f => f.name)
        const cName = (props.containerName || props.containerId || 'container').replace(/[^a-zA-Z0-9._-]/g, '_')
        await downloadBatchServerFiles(props.serverId, baseDir, names, `${cName}-logs.zip`)
        hostFilesTableRef.value?.clearSelection?.()
        return
      }
    }

    for (const f of selectedHostFiles.value) {
      await downloadContainerAssociatedLog(
        props.serverId,
        props.containerId,
        props.containerName || props.containerId,
        f
      )
    }
    hostFilesTableRef.value?.clearSelection?.()
  } catch (err: any) {
    ElMessage.error(`批量下载失败: ${err.message}`)
  } finally {
    downloading.value = false
  }
}

const handleDownloadCommand = async (cmd: string) => {
  if (!props.serverId) return
  if (cmd === 'view_snapshot') {
    const content = filteredBlocks.value.map(b => b.rawText).join('\n')
    if (!content) {
      ElMessage.warning('当前视窗暂无可导出的日志内容')
      return
    }
    const base = (props.containerName || props.serviceName || props.containerId || 'logs').replace(/[^a-zA-Z0-9._-]/g, '_')
    const stamp = new Date().toISOString().slice(0, 19).replace(/[-:T]/g, '')
    downloading.value = true
    try {
      await downloadTextContent(`${base}-view-${stamp}.log`, content, 'text/plain;charset=utf-8')
    } catch (err: any) {
      ElMessage.error(`导出失败: ${err.message}`)
    } finally {
      downloading.value = false
    }
    return
  }

  downloading.value = true
  try {
    if (props.logMode === 'host') {
      if (!currentHostLogPath.value) return
      await downloadServerFile(props.serverId, currentHostLogPath.value, currentHostLogName.value || 'service.log')
      return
    }

    const cName = props.containerName || props.containerId
    const f = activeSelectedDockerFile.value
    if (f) {
      switch (cmd) {
        case 'file_full':
          await downloadContainerAssociatedLog(props.serverId, props.containerId, cName, f)
          break
        case 'file_gzip':
          await downloadContainerAssociatedLog(props.serverId, props.containerId, cName, f, { gzip: true })
          break
        case 'file_tail_10000':
          await downloadContainerAssociatedLog(props.serverId, props.containerId, cName, f, { tail: 10000 })
          break
      }
      return
    }

    switch (cmd) {
      case 'primary_direct_file':
        if (primaryDirectHostFile.value) {
          await downloadContainerAssociatedLog(props.serverId, props.containerId, cName, primaryDirectHostFile.value)
        }
        break
      case 'stdout_full':
        await downloadContainerStdoutLogs(props.serverId, props.containerId, cName, { tail: 0 })
        break
      case 'stdout_gzip':
        await downloadContainerStdoutLogs(props.serverId, props.containerId, cName, { tail: 0, gzip: true })
        break
      case 'stdout_today':
        await downloadContainerStdoutLogs(props.serverId, props.containerId, cName, { since: 'today' })
        break
      case 'stdout_1h':
        await downloadContainerStdoutLogs(props.serverId, props.containerId, cName, { since: '1h' })
        break
      case 'stdout_tail_5000':
        await downloadContainerStdoutLogs(props.serverId, props.containerId, cName, { tail: 5000 })
        break
    }
  } catch (err: any) {
    ElMessage.error(`下载日志失败: ${err.message}`)
  } finally {
    downloading.value = false
  }
}

const hostLogFiles = ref<ServiceLogFile[]>([])
const currentHostLogPath = ref('')
const currentHostLogName = computed(() => {
  const f = hostLogFiles.value.find(item => item.path === currentHostLogPath.value)
  return f ? f.name : (currentHostLogPath.value.split('/').pop() || '')
})

const fetchHostLogFiles = async () => {
  if (!props.serverId) return
  const seq = dialogSessionSeq
  try {
    const res: any = await getServiceLogsList(props.serverId, props.serviceType || 'nginx')
    if (!props.modelValue || seq !== dialogSessionSeq) return
    hostLogFiles.value = res.data || []
    if (hostLogFiles.value.length > 0) {
      if (!currentHostLogPath.value || !hostLogFiles.value.some(f => f.path === currentHostLogPath.value)) {
        currentHostLogPath.value = props.hostLogPath || hostLogFiles.value[0].path
      }
    } else if (props.hostLogPath) {
      currentHostLogPath.value = props.hostLogPath
    }
    if (!props.modelValue || seq !== dialogSessionSeq) return
    connectWebSocket()
  } catch (err: any) {
    if (!props.modelValue || seq !== dialogSessionSeq) return
    ElMessage.error(`探测宿主机服务日志失败: ${err.message}`)
  }
}

const handleHostLogChange = () => {
  clearPausedBuffer()
  isPaused.value = false
  pauseReason.value = null
  logs.value = ''
  selectedBlockId.value = null
  autoScroll.value = true
  lastScrollTop = 0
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
      if (parsed.height) return Math.min(window.innerHeight - 60, Math.max(520, parsed.height))
    }
  } catch (_) {}
  return Math.min(760, Math.max(540, Math.floor(window.innerHeight * 0.82)))
}

const dialogWidth = ref(getInitialWidth())
const dialogHeight = ref(getInitialHeight())
const isResizing = ref(false)
const resizeCursor = ref('default')

// 弹窗自适应尺寸记忆

const resetDefaultSize = () => {
  dialogWidth.value = Math.min(1280, Math.floor(window.innerWidth * 0.85))
  dialogHeight.value = Math.min(760, Math.max(540, Math.floor(window.innerHeight * 0.82)))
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
type PauseReason = 'manual' | 'scroll' | 'select' | null

const MAX_LOG_LENGTH = 320000 // 主视窗最大字符缓冲区保护
const MAX_PAUSED_BUFFER = 512000 // 暂停期间后台暂存上限，避免长时暂停内存溢出

const logs = ref('')
const connecting = ref(false)
const connectionStatus = ref<'connected' | 'idle' | 'disconnected'>('disconnected')
const tailLines = ref(200)
const idleTimeout = ref(60) // 默认 1 分钟自动休眠断开，彻底释放服务器端资源
const searchKeyword = ref('')
const autoScroll = ref(true)
const isPaused = ref(false)
const pauseReason = ref<PauseReason>(null)
const pausedLineCount = ref(0)
const pausedBufferTrimmed = ref(false)
const logContainer = ref<HTMLElement | null>(null)
const selectedBlockId = ref<number | null>(null)

let ws: WebSocket | null = null
let idleTicker: any = null
let lastLogTime = Date.now()
const remainingIdleSeconds = ref(60)
let pendingLogChunk = ''
let pausedBuffer = ''
let flushTimer: ReturnType<typeof setTimeout> | null = null
let isProgrammaticScroll = false
let lastScrollTop = 0
let isPointerSelecting = false
let pendingScrollRaf: number | null = null

const trimToLineBoundary = (text: string, maxLen: number): { text: string; trimmed: boolean } => {
  if (text.length <= maxLen) return { text, trimmed: false }
  const sliceStart = text.length - maxLen
  const nextNewline = text.indexOf('\n', sliceStart)
  if (nextNewline !== -1 && nextNewline + 1 < text.length) {
    return { text: text.slice(nextNewline + 1), trimmed: true }
  }
  return { text: text.slice(sliceStart), trimmed: true }
}

const countChunkLines = (chunk: string): number => {
  if (!chunk) return 0
  let count = 0
  const parts = chunk.split('\n')
  for (let i = 0; i < parts.length; i++) {
    if (parts[i].trim().length > 0) count++
  }
  return count
}

const clearPausedBuffer = () => {
  pausedBuffer = ''
  pausedLineCount.value = 0
  pausedBufferTrimmed.value = false
}

const appendToPausedBuffer = (chunk: string) => {
  if (!chunk) return
  pausedLineCount.value += countChunkLines(chunk)
  const { text, trimmed } = trimToLineBoundary(pausedBuffer + chunk, MAX_PAUSED_BUFFER)
  pausedBuffer = text
  if (trimmed) {
    pausedBufferTrimmed.value = true
  }
}

const clearPendingLogs = () => {
  if (flushTimer !== null) {
    clearTimeout(flushTimer)
    flushTimer = null
  }
  pendingLogChunk = ''
}

const pauseLogs = (reason: Exclude<PauseReason, null> = 'manual') => {
  if (isPaused.value) {
    if (reason === 'manual') {
      pauseReason.value = 'manual'
    }
    return
  }

  // 把已入队但尚未刷上 DOM 的片段并入暂存，保证画面立刻冻结在肉眼所见帧
  if (flushTimer !== null) {
    clearTimeout(flushTimer)
    flushTimer = null
  }
  if (pendingLogChunk) {
    appendToPausedBuffer(pendingLogChunk)
    pendingLogChunk = ''
  }

  isPaused.value = true
  pauseReason.value = reason
  autoScroll.value = false
}

const resumeLogs = (options?: { jumpToBottom?: boolean }) => {
  const jumpToBottom = options?.jumpToBottom ?? true
  isPaused.value = false
  pauseReason.value = null
  autoScroll.value = jumpToBottom

  const merged = pausedBuffer + pendingLogChunk
  clearPausedBuffer()
  clearPendingLogs()

  if (merged) {
    logs.value = trimToLineBoundary(logs.value + merged, MAX_LOG_LENGTH).text
  }

  if (jumpToBottom) {
    nextTick(scrollToBottom)
  }
}

const flushPausedOnly = () => {
  if (!pausedBuffer && !pendingLogChunk) return
  const merged = pausedBuffer + pendingLogChunk
  clearPausedBuffer()
  clearPendingLogs()
  logs.value = trimToLineBoundary(logs.value + merged, MAX_LOG_LENGTH).text
  autoScroll.value = true
  nextTick(scrollToBottom)
}

const togglePause = () => {
  if (isPaused.value) {
    resumeLogs({ jumpToBottom: true })
    return
  }
  if (connectionStatus.value !== 'connected' || activeSelectedDockerFile.value?.isCompressed) {
    return
  }
  pauseLogs('manual')
}

const flushPendingLogs = () => {
  if (flushTimer !== null) {
    clearTimeout(flushTimer)
    flushTimer = null
  }
  if (!pendingLogChunk) return
  if (isPaused.value) {
    appendToPausedBuffer(pendingLogChunk)
    pendingLogChunk = ''
    return
  }
  if (isPointerSelecting) {
    return
  }
  const chunk = pendingLogChunk
  pendingLogChunk = ''
  logs.value = trimToLineBoundary(logs.value + chunk, MAX_LOG_LENGTH).text
  lastLogTime = Date.now()
  remainingIdleSeconds.value = idleTimeout.value
  nextTick(scrollToBottom)
}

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
const clearSelectedBlock = () => {
  selectedBlockId.value = null
  if (isPaused.value && pauseReason.value === 'select' && connectionStatus.value === 'connected') {
    resumeLogs({ jumpToBottom: true })
  }
}

const selectBlock = (id: number) => {
  // 用户刚完成划选复制时，不切换块聚焦，避免触发顶部控制条撑开导致选区错位
  const selectionText = window.getSelection()?.toString().trim()
  if (selectionText) return

  if (selectedBlockId.value === id) {
    clearSelectedBlock()
  } else {
    selectedBlockId.value = id
    if (!isPaused.value && connectionStatus.value === 'connected') {
      pauseLogs('select')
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
  if (!autoScroll.value || isPaused.value || !logContainer.value) return
  const el = logContainer.value
  isProgrammaticScroll = true
  el.scrollTop = el.scrollHeight
  lastScrollTop = el.scrollTop
  if (pendingScrollRaf !== null) {
    cancelAnimationFrame(pendingScrollRaf)
  }
  pendingScrollRaf = requestAnimationFrame(() => {
    pendingScrollRaf = null
    if (logContainer.value) {
      lastScrollTop = logContainer.value.scrollTop
    }
    isProgrammaticScroll = false
  })
}

const handleWheel = (e: WheelEvent) => {
  if (isPaused.value || connectionStatus.value !== 'connected') return
  if (e.deltaY >= 0 || !logContainer.value) return
  const { scrollHeight, clientHeight } = logContainer.value
  if (scrollHeight > clientHeight + 4) {
    pauseLogs('scroll')
  }
}

const handleScroll = () => {
  if (!logContainer.value) return
  const { scrollTop, scrollHeight, clientHeight } = logContainer.value
  const delta = scrollTop - lastScrollTop
  lastScrollTop = scrollTop

  if (isProgrammaticScroll) return

  const distanceToBottom = scrollHeight - scrollTop - clientHeight
  if (!isPaused.value && connectionStatus.value === 'connected' && delta < -2 && distanceToBottom > 36) {
    pauseLogs('scroll')
  } else if (isPaused.value && pauseReason.value === 'scroll' && delta > 0 && distanceToBottom <= 8) {
    resumeLogs({ jumpToBottom: true })
  }
}

const handleLogMouseUp = () => {
  isPointerSelecting = false
  const selectedText = window.getSelection()?.toString().trim()
  if (selectedText && connectionStatus.value === 'connected') {
    pauseLogs('select')
    return
  }
  if (!isPaused.value && pendingLogChunk && flushTimer === null) {
    flushPendingLogs()
  }
}

const handleLogMouseDown = (e: MouseEvent) => {
  if (e.button !== 0 || isPaused.value || connectionStatus.value !== 'connected') return
  const target = e.target as HTMLElement | null
  if (!target?.closest('.log-block')) return
  isPointerSelecting = true
  window.addEventListener('mouseup', handleLogMouseUp, { once: true })
}

const handleKeydown = (e: KeyboardEvent) => {
  if (!dialogVisible.value || e.code !== 'Space') return
  if (e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return

  const activeEl = document.activeElement as HTMLElement | null
  if (activeEl) {
    const tag = activeEl.tagName
    if (
      tag === 'INPUT' ||
      tag === 'TEXTAREA' ||
      tag === 'SELECT' ||
      tag === 'BUTTON' ||
      tag === 'A' ||
      activeEl.isContentEditable ||
      activeEl.closest('.el-select, .el-input')
    ) {
      return
    }
  }

  if (connectionStatus.value === 'connected' || isPaused.value) {
    e.preventDefault()
    togglePause()
  }
}

const clearLogs = () => {
  clearPendingLogs()
  clearPausedBuffer()
  logs.value = ''
  selectedBlockId.value = null
  lastScrollTop = 0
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
  if (!props.modelValue || !props.serverId) return
  if (props.logMode === 'docker' && !props.containerId) return
  if (props.logMode === 'host' && !currentHostLogPath.value) return
  closeWebSocket()
  clearPendingLogs()
  clearPausedBuffer()
  isPaused.value = false
  pauseReason.value = null
  autoScroll.value = true
  lastScrollTop = 0

  connecting.value = true
  let wsUrl = ''
  if (props.logMode === 'host') {
    wsUrl = getHostLogsWsUrl(props.serverId, currentHostLogPath.value, tailLines.value)
  } else if (activeSelectedDockerFile.value) {
    const f = activeSelectedDockerFile.value
    const targetPath = f.sourceType === 'container_internal' ? (f.containerPath || '') : (f.hostPath || f.containerPath || '')
    if (!targetPath) {
      connecting.value = false
      return
    }
    wsUrl = getContainerHostLogWsUrl(props.serverId, props.containerId, f.sourceType, targetPath, tailLines.value)
  } else {
    wsUrl = getContainerLogsWsUrl(props.serverId, props.containerId, tailLines.value)
  }

  let currentWs: WebSocket
  try {
    currentWs = new WebSocket(wsUrl)
    ws = currentWs
  } catch (err: any) {
    connecting.value = false
    connectionStatus.value = 'disconnected'
    ElMessage.error(`建立日志连接失败: ${err.message}`)
    return
  }

  currentWs.onopen = () => {
    if (ws !== currentWs || !props.modelValue) {
      if (ws === currentWs) {
        ws = null
      }
      currentWs.onopen = null
      currentWs.onmessage = null
      currentWs.onclose = null
      currentWs.onerror = null
      currentWs.close(1000, 'closed')
      return
    }
    connecting.value = false
    connectionStatus.value = 'connected'
    lastLogTime = Date.now()
    remainingIdleSeconds.value = idleTimeout.value
    startIdleCheck()
  }

  currentWs.onmessage = (event) => {
    if (ws !== currentWs) return
    if (typeof event.data === 'string') {
      lastLogTime = Date.now()
      remainingIdleSeconds.value = idleTimeout.value

      // 暂停状态下仅追加到后台暂存缓冲，绝不触碰主视窗 logs，保障排查现场完全静止
      if (isPaused.value) {
        appendToPausedBuffer(event.data)
        return
      }

      pendingLogChunk = trimToLineBoundary(pendingLogChunk + event.data, MAX_LOG_LENGTH).text
      // 合并高频日志帧（60ms 批量刷新一次），避免大流量容器追踪时 UI 主线程卡顿转圈
      if (flushTimer === null) {
        flushTimer = setTimeout(flushPendingLogs, 60)
      }
    }
  }

  currentWs.onerror = (err) => {
    if (ws !== currentWs) return
    console.error('WebSocket 日志通道异常', err)
    connecting.value = false
  }

  currentWs.onclose = () => {
    if (ws !== currentWs) return
    if (isPaused.value) {
      if (pendingLogChunk) {
        appendToPausedBuffer(pendingLogChunk)
        clearPendingLogs()
      }
    } else {
      flushPendingLogs()
    }
    connecting.value = false
    if (connectionStatus.value === 'connected') {
      connectionStatus.value = 'disconnected'
    }
    stopIdleCheck()
  }
}

// 安全关闭长连接（触发 Go 后端立即杀掉远端 docker logs 进程）
const closeWebSocket = () => {
  clearPendingLogs()
  if (ws) {
    const target = ws
    ws = null
    target.onopen = null
    target.onmessage = null
    target.onclose = null
    target.onerror = null
    if (target.readyState === WebSocket.OPEN || target.readyState === WebSocket.CONNECTING) {
      target.close(1000, 'closed')
    }
  }
  stopIdleCheck()
}

const cleanupDialogSession = () => {
  dialogSessionSeq++
  window.removeEventListener('keydown', handleKeydown)
  window.removeEventListener('mouseup', handleLogMouseUp)
  window.removeEventListener('pagehide', closeWebSocket)
  window.removeEventListener('beforeunload', closeWebSocket)
  if (pendingScrollRaf !== null) {
    cancelAnimationFrame(pendingScrollRaf)
    pendingScrollRaf = null
  }
  isPointerSelecting = false
  clearPausedBuffer()
  isPaused.value = false
  pauseReason.value = null
  closeWebSocket()
  connecting.value = false
  hostLogsLoading.value = false
  connectionStatus.value = 'disconnected'
}

const handleDialogClose = () => {
  cleanupDialogSession()
}

const disconnectManually = () => {
  connectionStatus.value = 'idle'
  isPaused.value = false
  pauseReason.value = null
  clearPausedBuffer()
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
  clearPausedBuffer()
  isPaused.value = false
  pauseReason.value = null
  logs.value = ''
  selectedBlockId.value = null
  autoScroll.value = true
  lastScrollTop = 0
  connectWebSocket()
}

watch(() => props.modelValue, (isOpen) => {
  if (isOpen) {
    dialogSessionSeq++
    clearPausedBuffer()
    isPaused.value = false
    pauseReason.value = null
    isPointerSelecting = false
    logs.value = ''
    selectedBlockId.value = null
    autoScroll.value = true
    lastScrollTop = 0
    activeDockerSource.value = 'stdout'
    hostReport.value = null
    selectedHostFiles.value = []
    showHostFilesPanel.value = false
    window.addEventListener('keydown', handleKeydown)
    window.addEventListener('pagehide', closeWebSocket)
    window.addEventListener('beforeunload', closeWebSocket)
    if (props.logMode === 'host') {
      fetchHostLogFiles()
    } else {
      fetchDockerHostLogs()
      connectWebSocket()
    }
  } else {
    // 关键：弹窗一旦关闭，立即 100% 斩断 WebSocket 连接，后端杀死远端追踪进程
    cleanupDialogSession()
  }
})

onBeforeUnmount(() => {
  cleanupDialogSession()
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
  background: var(--bg-surface) !important;
  box-sizing: border-box !important;
}

.el-dialog.logs-dialog .el-dialog__header {
  margin-right: 0 !important;
  padding: 12px 18px 8px 18px !important;
  flex-shrink: 0 !important;
  border-bottom: 1px solid var(--border-hairline) !important;
}

.el-dialog.logs-dialog .el-dialog__body {
  padding: 8px 16px 14px 16px !important;
  overflow: hidden !important;
  box-sizing: border-box !important;
  display: flex !important;
  flex-direction: column !important;
  flex: 1 !important;
  min-height: 0 !important;
}

.el-dialog.logs-dialog.is-fullscreen {
  height: 98vh !important;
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
  color: var(--ink-primary);
}

.drag-hint {
  font-size: 11px;
  color: var(--ink-muted);
  background: var(--bg-subtle);
  padding: 1px 6px;
  border-radius: 8px;
  font-weight: 500;
}

.size-hint {
  font-size: 11px;
  color: var(--ink-secondary);
  background: var(--bg-subtle);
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

/* 宿主机日志文件反查定位条与展开列表 */
.host-locator-wrap {
  flex-shrink: 0;
  margin-bottom: 8px;
}

.host-locator-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 12px;
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-hairline);
}

.host-locator-bar.diag-healthy {
  background: rgba(16, 185, 129, 0.06);
  border-color: rgba(16, 185, 129, 0.25);
}

.host-locator-bar.diag-warn {
  background: rgba(245, 158, 11, 0.08);
  border-color: rgba(245, 158, 11, 0.35);
}

.locator-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 220px;
  flex: 1;
}

.diag-badge {
  font-size: 11px;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 10px;
  flex-shrink: 0;
}

.badge-healthy {
  background: rgba(16, 185, 129, 0.14);
  color: #047857;
}

.badge-warn {
  background: rgba(245, 158, 11, 0.16);
  color: #b45309;
}

.badge-info {
  background: rgba(59, 130, 246, 0.12);
  color: #1d4ed8;
}

.diag-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.locator-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.diag-detail-box {
  margin-top: 6px;
  padding: 6px 10px;
  border-radius: 6px;
  background: var(--status-warn-bg);
  border: 1px solid var(--status-warn-border);
  font-size: 12px;
  line-height: 1.5;
  color: var(--status-warn);
}

.host-files-drawer {
  margin-top: 6px;
  border: 1px solid var(--border-hairline);
  border-radius: 8px;
  background: var(--bg-surface);
  overflow: hidden;
}

.host-files-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-hairline);
  flex-wrap: wrap;
}

.hf-header-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.hf-title {
  font-size: 12px;
  font-weight: 700;
  color: var(--ink-primary);
}

.hf-mount-summary {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--ink-muted);
  flex-wrap: wrap;
}

.mount-jump-link {
  background: var(--accent-primary-soft);
  color: var(--accent-primary);
  border: 1px solid var(--border-strong);
  border-radius: 5px;
  padding: 1px 6px;
  font-size: 11px;
  cursor: pointer;
}

.mount-jump-link:hover {
  border-color: var(--accent-primary);
}

.hf-header-right {
  display: flex;
  align-items: center;
  gap: 6px;
}

.hf-name-cell {
  display: flex;
  align-items: center;
  gap: 6px;
}

.hf-name {
  font-weight: 600;
  color: var(--ink-primary);
}

.mono-val {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.tag-active {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(16, 185, 129, 0.14);
  color: #047857;
  flex-shrink: 0;
}

.tag-today {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(56, 189, 248, 0.14);
  color: #0284c7;
  flex-shrink: 0;
}

.hf-path-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.src-pill {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 4px;
  flex-shrink: 0;
}

.src-host_mount {
  background: rgba(16, 185, 129, 0.12);
  color: #047857;
}

.src-container_internal {
  background: rgba(245, 158, 11, 0.14);
  color: #b45309;
}

.src-docker_json {
  background: rgba(100, 116, 139, 0.12);
  color: #475569;
}

.hf-path {
  font-size: 11.5px;
  color: var(--ink-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.hf-row-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
}

/* 顶部控制栏：固定高度 */
.logs-toolbar {
  flex-shrink: 0;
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

.btn-paused-count {
  margin-left: 3px;
  font-family: monospace;
  font-size: 11px;
  opacity: 0.92;
}

/* 实时状态提示横幅 */
.stream-status-bar {
  flex-shrink: 0;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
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

.stream-status-bar.paused {
  background: rgba(245, 158, 11, 0.1);
  border: 1px solid rgba(245, 158, 11, 0.35);
  color: #92400e;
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

:global(html.dark) .stream-status-bar.connected {
  background: rgba(16, 185, 129, 0.12);
  border-color: rgba(16, 185, 129, 0.3);
  color: #6ee7b7;
}

:global(html.dark) .stream-status-bar.paused {
  background: rgba(245, 158, 11, 0.14);
  border-color: rgba(245, 158, 11, 0.4);
  color: #fcd34d;
}

:global(html.dark) .stream-status-bar.idle {
  background: rgba(245, 158, 11, 0.1);
  border-color: rgba(245, 158, 11, 0.3);
  color: #fbbf24;
}

:global(html.dark) .stream-status-bar.disconnected {
  background: rgba(148, 163, 184, 0.12);
  border-color: rgba(148, 163, 184, 0.25);
  color: #cbd5e1;
}

.status-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}

.status-actions {
  display: flex;
  align-items: center;
  flex-shrink: 0;
  gap: 8px;
}

.paused-dot {
  width: 8px;
  height: 8px;
  border-radius: 2px;
  background: #f59e0b;
  flex-shrink: 0;
}

.live-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #10b981;
  flex-shrink: 0;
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
  flex-shrink: 0;
}

.offline-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #94a3b8;
  flex-shrink: 0;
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

/* 终端输出视窗容器：承接悬浮恢复胶囊并严禁溢出弹窗 */
.log-viewer-wrapper {
  position: relative;
  flex: 1;
  min-height: 180px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border-radius: 8px;
}

/* 终端输出视窗：flex 自适应剩余空间，100% 严禁溢出顶出弹窗底框 */
.log-viewer {
  display: block;
  flex: 1;
  min-height: 0;
  height: 100%;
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

.paused-floating-pill {
  position: absolute;
  right: 18px;
  bottom: 14px;
  z-index: 25;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 7px 14px;
  border-radius: 999px;
  border: 1px solid rgba(245, 158, 11, 0.55);
  background: rgba(15, 23, 42, 0.92);
  backdrop-filter: blur(10px);
  color: #fde68a;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45), 0 0 0 1px rgba(245, 158, 11, 0.15);
  transition: transform 0.15s ease, border-color 0.15s ease, background 0.15s ease;
}

.paused-floating-pill:hover {
  transform: translateY(-1px);
  background: rgba(30, 41, 59, 0.96);
  border-color: rgba(56, 189, 248, 0.7);
  color: #f8fafc;
}

.pill-dot {
  width: 7px;
  height: 7px;
  border-radius: 2px;
  background: #f59e0b;
}

.pill-count-badge {
  padding: 1px 7px;
  border-radius: 999px;
  background: rgba(245, 158, 11, 0.22);
  color: #fcd34d;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 11px;
}

.pill-action-text {
  color: #38bdf8;
  font-weight: 600;
}

.paused-pill-fade-enter-active,
.paused-pill-fade-leave-active {
  transition: opacity 0.18s ease, transform 0.18s ease;
}

.paused-pill-fade-enter-from,
.paused-pill-fade-leave-to {
  opacity: 0;
  transform: translateY(6px);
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
